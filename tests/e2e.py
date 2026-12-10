#!/usr/bin/env python3
"""按 e2e-cases.jsonl 执行隔离的 tmux 验收并归档。"""

import argparse
import hashlib
import json
import os
import platform
import re
import shlex
import shutil
import signal
import subprocess
import sys
import tempfile
import time
from datetime import datetime, timezone
from pathlib import Path

sys.dont_write_bytecode = True
from e2e_scenarios import SCENARIOS

ROOT = Path(__file__).resolve().parent.parent
MANIFEST = ROOT / "tests/e2e-cases.jsonl"
RESULTS = ROOT / "results"
WAIT = 8


class Failure(Exception):
    """消息只使用脚本构造的诊断，可以归档。"""


def require(condition, message):
    if not condition:
        raise Failure(message)


def utc():
    return datetime.now(timezone.utc)


def load_cases():
    cases = [json.loads(line) for line in MANIFEST.read_text(encoding="utf-8").splitlines()]
    ids = [case["id"] for case in cases]
    if len(ids) != len(set(ids)) or set(ids) != SCENARIOS.keys():
        raise ValueError("用例 ID 必须唯一，且和场景函数一一对应")
    for case in cases:
        for field in ("spec", "prerequisites", "steps", "assertions"):
            if not isinstance(case[field], list) or not case[field]:
                raise ValueError(f"{case['id']}: {field} 必须为非空数组")
        for pointer in case["spec"]:
            if not (ROOT / pointer["path"]).is_file() or not pointer["section"]:
                raise ValueError(f"{case['id']}: 无效规格引用")
    return cases


def run_process(args, *, env, cwd, stdin=None, timeout=WAIT):
    return subprocess.run(args, input=b"" if stdin is None else stdin, capture_output=True,
                          cwd=cwd, env=env, timeout=timeout)


def minimal_env(home):
    return {"HOME": str(home), "ZDOTDIR": str(home), "PATH": os.defpath,
            "LANG": "C.UTF-8", "LC_ALL": "C.UTF-8", "TERM": "screen-256color"}


def find_tool(name):
    path = shutil.which(name)
    require(path is not None, f"缺少工具：{name}")
    return str(Path(path).resolve())


def binary_record(path, source):
    require(path.is_file() and os.access(path, os.X_OK), f"{source} 二进制不存在或不可执行")
    with path.open("rb") as stream:
        digest = hashlib.sha256()
        for block in iter(lambda: stream.read(1 << 20), b""):
            digest.update(block)
    return {"source": source, "sha256": digest.hexdigest(),
            **({"path": str(path)} if source == "explicit" else {})}


def prepare_binary(scratch, explicit, summary):
    tool_home = scratch / "build-home"
    tool_home.mkdir()
    env = minimal_env(tool_home)
    env["TMPDIR"] = str(scratch)
    env["GIT_CONFIG_NOSYSTEM"] = "1"
    git = shutil.which("git")
    if git:
        head = run_process([git, "rev-parse", "HEAD"], env=env, cwd=ROOT)
        dirty = run_process([git, "status", "--porcelain"], env=env, cwd=ROOT)
        summary["worktree"] = {
            "head": head.stdout.decode("ascii").strip() if head.returncode == 0 else None,
            "dirty": bool(dirty.stdout) if dirty.returncode == 0 else None,
        }
    if explicit is not None:
        summary["binary"] = binary_record(explicit, "explicit")
        return explicit

    go = find_tool("go")
    # 只定位已缓存的依赖；构建在临时 HOME 下执行，禁止 Go 下载。
    host = os.environ.copy()
    host.update(GOENV="off", GOTOOLCHAIN="local")
    cached = run_process([go, "env", "GOCACHE", "GOMODCACHE"], env=host, cwd=ROOT)
    require(cached.returncode == 0, "无法读取 Go 缓存位置")
    cache, modules = os.fsdecode(cached.stdout).splitlines()
    path = scratch / "kubenav"
    env.update(PATH=host["PATH"], GOENV="off", GOTOOLCHAIN="local", GOCACHE=cache,
               GOMODCACHE=modules, GOPROXY="off", GOSUMDB="off", CGO_ENABLED="1")
    result = run_process([go, "build", "-mod=readonly", "-o", str(path), "./cmd/kubenav"],
                         env=env, cwd=ROOT, timeout=180)
    require(result.returncode == 0, f"离线构建失败（退出 {result.returncode}）；检查依赖缓存及 C 编译器")
    summary["binary"] = binary_record(path, "worktree")
    return path


class Sandbox:
    def __init__(self, root, log, binary, baseline, tmux, zsh):
        self.root, self.log, self.binary, self.baseline = root, log, binary, baseline
        self.tmux, self.zsh = tmux, zsh
        self.home = root / "home"
        self.xdg = root / "xdg"
        self.library = root / "library with spaces"
        self.bin_dir = root / "bin"
        self.default = self.home / ".kube/config"
        self.settings = self.xdg / "kswitch/config.json"
        self.socket = root / "t"
        require(len(os.fsencode(self.socket)) < 104, "临时目录过长，无法创建 tmux socket；请使用较短的 TMPDIR")
        for directory in (self.default.parent, self.settings.parent, self.bin_dir):
            directory.mkdir(parents=True)
        (self.bin_dir / "kubenav").symlink_to(binary)
        self.env = minimal_env(self.home)
        self.env.update(SHELL=zsh, TMPDIR=str(root), KUBENAV_HOME=str(self.library),
                        XDG_CONFIG_HOME=str(self.xdg), PATH=f"{self.bin_dir}:{os.defpath}")
        self.language("en")
        self.serial = 0

    def note(self, text):
        print(text, file=self.log, flush=True)

    def check(self, condition, description):
        require(condition, description)
        self.note(f"检查通过：{description}")

    def language(self, language):
        self.settings.write_text(json.dumps({"language": language}) + "\n", encoding="utf-8")

    def config_files(self, library=None):
        return {path.name: path.read_bytes() for path in
                ((library or self.library) / "configs").glob("*.yaml")}

    def cli(self, *args, code=0, stdin=None, binary=None, env=None, expected=(), absent=()):
        process_env = {**self.env, **(env or {})}
        if binary is not None and binary == self.baseline:
            process_env["KSWITCH_HOME"] = process_env.pop("KUBENAV_HOME")
        result = run_process([str(binary or self.binary), *map(str, args)],
                             cwd=self.root, env=process_env, stdin=stdin)
        self.check(result.returncode == code,
                   f"CLI {args[0]} 退出 {result.returncode}（预期 {code}）")
        self.match(result.stdout.decode("utf-8", "replace") +
                   result.stderr.decode("utf-8", "replace"), expected, absent)
        return result

    def match(self, output, expected=(), absent=()):
        for fragment in expected:
            self.check(fragment in output, f"观察到 {fragment!r}")
        for fragment in absent:
            # 负向检查的待匹配值有时本身是合成凭据，不持久化它。
            self.check(fragment not in output, "未出现禁止输出的片段")

    def mux(self, *args, check=True):
        result = run_process([self.tmux, "-S", str(self.socket), "-f", "/dev/null", *args],
                             env=self.env, cwd=self.root)
        if check:
            require(result.returncode == 0, f"tmux {args[0]} 失败（退出 {result.returncode}）")
        return result

    def shell(self, pane="main"):
        self.mux("new-session", "-d", "-x", "180", "-y", "42", "-s", pane, "-c", str(self.root),
                 "/usr/bin/env", "-i", *(f"{key}={value}" for key, value in self.env.items()),
                 self.zsh, "-dfi")
        self.command("test -t 0 && test -t 1 && test -t 2", pane=pane)
        return pane

    def keys(self, pane, *keys):
        self.note(f"tmux [{pane}] 按键：{' '.join(keys)}")
        self.mux("send-keys", "-t", f"={pane}:0.0", *keys)

    def text(self, pane, text):
        self.mux("send-keys", "-t", f"={pane}:0.0", "-l", "--", text)

    def input(self, pane, text):
        if text:
            self.text(pane, text)
        self.keys(pane, "Enter")

    def capture(self, pane, history=False):
        args = ["-J", "-S", "-"] if history else []
        return self.mux("capture-pane", "-p", *args, "-t", f"={pane}:0.0").stdout.decode(
            "utf-8", "replace")

    def wait(self, pane, *fragments, command=None, screen=False, missing=()):
        deadline = time.monotonic() + WAIT
        while time.monotonic() < deadline:
            text = self.capture(pane, history=not screen)
            if command is not None and not screen:
                text = text.partition(f"\n__BEGIN_{command}__\n")[2]
            if all(fragment in text for fragment in fragments) and not any(
                    fragment in text for fragment in missing):
                self.note(f"tmux [{pane}] 观察到：" + " / ".join(repr(f) for f in fragments))
                return text
            time.sleep(0.05)
        raise Failure(f"tmux [{pane}] 等待超时：未达到界面条件 "
                      f"（显示 {fragments!r}；隐藏 {missing!r}）")

    def start(self, args, pane="main"):
        self.serial += 1
        serial = self.serial
        if not isinstance(args, str):
            label = f"kubenav {args[0]}" if args else "kubenav（裸命令）"
            args = shlex.join(["kubenav", *map(str, args)])
        else:
            label = "场景内 zsh 检查"
        self.note(f"tmux [{pane}] 执行：{label}")
        self.input(pane, f"printf '\\n__BEGIN_{serial}__\\n'; {args}; "
                         f"rc=$?; printf '\\n__END_{serial}__=%s\\n' \"$rc\"")
        return serial

    def finish(self, serial, pane="main", code=0, expected=(), absent=()):
        end = f"__END_{serial}__="
        text = self.wait(pane, end, command=serial)
        output, _, status = text.partition(f"\n{end}")
        self.check(bool(re.match(rf"^{code}\n", status)),
                   f"tmux [{pane}] 命令 {serial} 应退出 {code}"
                   + (f"（观察到 {status.splitlines()[0]}）" if re.match(r"^\d+\n", status) else ""))
        self.match(output, expected, absent)
        return output.strip()

    def command(self, args, pane="main", code=0, expected=(), absent=(), replies=()):
        serial = self.start(args, pane)
        for prompt, reply in replies:
            self.wait(pane, prompt, command=serial)
            self.input(pane, reply)
        return self.finish(serial, pane, code, expected, absent)

    def cleanup(self):
        self.mux("kill-server", check=False)
        deadline = time.monotonic() + WAIT
        while time.monotonic() < deadline:
            if self.mux("list-sessions", check=False).returncode != 0:
                self.note("已关闭本用例独立 tmux socket / server。")
                return
            time.sleep(0.05)
        raise Failure("隔离 tmux server 未关闭")


def run_case(case, batch, scratch, binary, baseline, tools):
    case_id = case["id"]
    if case.get("requires_baseline") and baseline is None:
        return "skipped", None, "未提供 --baseline", False
    evidence = f"{case_id}.log"
    status, reason, interrupted = "passed", None, False
    with (batch / evidence).open("x", encoding="utf-8") as log:
        sandbox = None
        try:
            with tempfile.TemporaryDirectory(prefix="c.", dir=scratch) as directory:
                try:
                    sandbox = Sandbox(Path(directory).resolve(), log, binary, baseline, *tools)
                    SCENARIOS[case_id](sandbox)
                finally:
                    if sandbox is not None:
                        sandbox.cleanup()
        except Failure as err:
            status, reason = "failed", str(err)
        except KeyboardInterrupt:
            status, reason, interrupted = "failed", "执行中断", True
        except Exception as err:
            status, reason = "failed", f"脚本或工具异常：{type(err).__name__}"
        if reason:
            print(f"失败：{reason}", file=log, flush=True)
    return status, evidence, reason, interrupted


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--case", action="append", help="稳定用例 ID（可重复）")
    parser.add_argument("--list", action="store_true", help="列出可执行用例")
    parser.add_argument("--binary", type=Path, help="使用显式指定的当前二进制")
    parser.add_argument("--baseline", type=Path, help="使用显式指定的旧版二进制")
    args = parser.parse_args()
    try:
        cases = load_cases()
    except (OSError, ValueError, KeyError, TypeError) as err:
        parser.error(f"{MANIFEST.name}：{err}")
    if args.list:
        for case in cases:
            print(f"{case['id']}: {case['steps'][0]}")
        return 0
    if args.case:
        unknown = set(args.case) - {case["id"] for case in cases}
        if unknown:
            parser.error("未知用例：" + ", ".join(sorted(unknown)))
        cases = [case for case in cases if case["id"] in args.case]

    started = utc()
    RESULTS.mkdir(exist_ok=True)
    batch = Path(tempfile.mkdtemp(prefix=started.strftime("batch-%Y%m%dT%H%M%SZ-"), dir=RESULTS))
    print(f"批次归档：{batch.relative_to(ROOT)}", flush=True)
    counts = dict(passed=0, failed=0, skipped=0, not_run=0)
    summary = {"batch_id": batch.name, "started_utc": started.isoformat(),
               "platform": {"system": platform.system(), "release": platform.release(),
                            "machine": platform.machine()},
               "manifest": {"path": str(MANIFEST.relative_to(ROOT)),
                            "sha256": hashlib.sha256(MANIFEST.read_bytes()).hexdigest()},
               "selected": [case["id"] for case in cases], "counts": counts,
               "binary": None, "baseline": None, "error": None}
    done = set()
    exit_code = 0

    def record(stream, case, status, begin, evidence=None, reason=None):
        row = {"id": case["id"], "spec": case["spec"], "status": status,
               "duration_seconds": round(time.monotonic() - begin, 3),
               "evidence": evidence, "reason": reason}
        stream.write(json.dumps(row, ensure_ascii=False) + "\n")
        stream.flush()
        done.add(case["id"])
        counts[status] += 1
        print(f"{status.upper()} {case['id']}" + (f" — {reason}" if reason else ""), flush=True)

    with (batch / "cases.jsonl").open("x", encoding="utf-8") as stream:
        try:
            with tempfile.TemporaryDirectory(prefix="kse.") as directory:
                scratch = Path(directory)
                tools = find_tool("tmux"), find_tool("zsh")
                binary = prepare_binary(scratch, args.binary.resolve() if args.binary else None, summary)
                baseline = args.baseline.resolve() if args.baseline else None
                if baseline is not None:
                    summary["baseline"] = binary_record(baseline, "explicit")
                for case in cases:
                    begin = time.monotonic()
                    status, evidence, reason, interrupted = run_case(
                        case, batch, scratch, binary, baseline, tools)
                    record(stream, case, status, begin, evidence, reason)
                    if interrupted:
                        raise KeyboardInterrupt
        except KeyboardInterrupt:
            summary["error"], exit_code = "执行中断", 130
        except Failure as err:
            summary["error"], exit_code = str(err), 1
        except Exception as err:
            summary["error"], exit_code = f"批次初始化或运行异常：{type(err).__name__}", 1
        finally:
            for case in cases:
                if case["id"] not in done:
                    record(stream, case, "not_run", time.monotonic(), reason=summary["error"])
            status = "failed" if exit_code or counts["failed"] else (
                "passed" if counts["passed"] else "skipped")
            summary.update(finished_utc=utc().isoformat(), status=status)
            (batch / "summary.json").write_text(json.dumps(summary, ensure_ascii=False, indent=2) + "\n",
                                                encoding="utf-8")
    return exit_code or bool(counts["failed"])


if __name__ == "__main__":
    os.umask(0o077)

    def interrupt(_signum, _frame):
        raise KeyboardInterrupt

    signal.signal(signal.SIGTERM, interrupt)
    sys.exit(main())
