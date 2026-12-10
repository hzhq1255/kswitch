"""场景只用合成配置；实际输出留在内存，归档仅记录已验证的文字。"""

import base64
import json
import os
import re
import shlex
import shutil
import ssl
import stat
import subprocess
import sys
import threading
import time
from collections import Counter
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

SCENARIOS = {}
PLUGIN = Path(__file__).resolve().parent.parent / "kubenav.plugin.zsh"
IMPORT = "Write the previewed changes?"
SECRET = "e2e-synthetic-credential"
REVIEW_PATH = "/apis/authentication.k8s.io/v1/selfsubjectreviews"
REVIEW_BETA_PATH = "/apis/authentication.k8s.io/v1beta1/selfsubjectreviews"
REVIEW_ALPHA_PATH = "/apis/authentication.k8s.io/v1alpha1/selfsubjectreviews"
REVIEW = {"apiVersion": "authentication.k8s.io/v1", "kind": "SelfSubjectReview"}


def scenario(function):
    SCENARIOS[function.__name__.replace("_", "-")] = function
    return function


def fixture(path, *contexts, namespace="lab", server=None, cluster=None, auth=None):
    server = server or f"https://{path.stem.replace(' ', '-')}.example.invalid"
    user = "fixture-user" if auth != {} else ""
    data = {
        "apiVersion": "v1", "kind": "Config", "current-context": contexts[0],
        "clusters": [{"name": "fixture-cluster", "cluster": {"server": server, **(cluster or {})}}],
        "users": [{"name": user, "user": {"token": SECRET} if auth is None else auth}] if user else [],
        "contexts": [{"name": name, "context": {"cluster": "fixture-cluster", "namespace": namespace,
                                               **({"user": user} if user else {})}}
                     for name in contexts],
    }
    path.write_text(json.dumps(data) + "\n", encoding="utf-8")
    return path


def import_file(s, path, *flags, binary=None):
    s.cli("import", "--no-edit", *flags, path, stdin=b"y\n", binary=binary, expected=("Saved",),
          absent=(SECRET,))


def script_entries(s, env=None):
    """机器协议：__complete 输出成对的 ID/名称，供脚本定位条目，顺序即库内顺序。"""
    output = s.cli("__complete", env=env, absent=(SECRET,)).stdout.decode()
    lines = output.splitlines()
    s.check(len(lines) % 2 == 0, "条目补全输出成对的 ID 与名称")
    return list(zip(lines[0::2], lines[1::2]))  # [(id, name), ...]


def entry_id(s, name, env=None):
    matches = [entry for entry, label in script_entries(s, env) if label == name]
    s.check(len(matches) == 1, f"机器协议恰好查到一条 {name}（实际 {len(matches)} 条）")
    found = matches[0]
    s.check(re.fullmatch(r"[0-9a-f]{32}", found) is not None, "ID 为 32 位十六进制")
    s.check(found in s.cli("show", name, env=env, absent=(SECRET,)).stdout.decode(),
            "人读详情也展示同一 ID，便于复制")
    return found


def managed(s, entry):
    return s.library / "configs" / f"{entry}.yaml"


def plain(result, expected, s, description):
    s.check(result.stdout == expected and result.stderr == b"", description)


@scenario
def cli_lifecycle(s):
    pane = s.shell()
    src = fixture(s.root / "origin.yaml", "shared")
    copy = src.read_bytes()
    other = fixture(s.root / "other.yaml", "shared")
    s.command(("help", "import"), expected=("--legacy", "--context", "--all-contexts", "--refresh"))
    s.command(("import",), replies=(("old config-* files", "1"), ("Local kubeconfig path", str(src)),
                                    ("Name [origin]:", "Lab"), ("Group []:", "West"),
                                    ("Tags (comma-separated) []:", "blue,offline"),
                                    ("Description []:", "initial note"), (IMPORT, "y")),
              expected=("Saved 1 entries.",), absent=(SECRET,))
    import_file(s, other, "--name", "Other")
    s.check(src.read_bytes() == copy and not s.default.exists(), "导入不改源文件或全局入口")
    lab, other_id = entry_id(s, "Lab"), entry_id(s, "Other")
    s.check(lab != other_id, "同名 context/user 来自不同来源，有不同 ID")
    initial = s.config_files()
    s.command(("ls", "--group", "West", "--status", "not probed", "blue"),
              expected=("Lab",), absent=("Other",))
    s.command(("show", lab), expected=("initial note", "shared", "fixture-user"), absent=(SECRET,))
    s.command(("edit", lab), replies=(("Name [Lab]:", "Renamed"), ("Group [West]:", "Platform"),
                                      ("Tags (comma-separated) [blue,offline]:", "east,verified"),
                                      ("Description [initial note]:", "edited note"),
                                      ("Save management info", "y")))
    s.command(("show", lab), expected=("Renamed", "Platform", "east,verified", "edited note"))
    s.check(s.config_files() == initial, "编辑只改元数据，不写受管 YAML")
    s.default.write_bytes(copy)
    s.command(("use", lab), code=1)
    s.check(not s.default.is_symlink() and s.default.read_bytes() == copy,
            "拒绝覆盖普通全局入口，内容未改")
    s.default.rename(s.default.with_suffix(".preserved"))
    s.command(("use", lab), expected=("Global default: Renamed",))
    s.check(s.default.readlink() == managed(s, lab), "全局软链指向指定受管 YAML")
    s.command(("rm", lab), code=1, expected=("global default; switch it before deleting",))
    s.check(s.default.readlink() == managed(s, lab) and s.config_files() == initial,
            "全局引用拒绝保留入口和条目")
    s.command(("Other",), expected=("Global default: Other",))
    s.command(f"KUBECONFIG={shlex.quote(str(managed(s, lab)))} kubenav rm {lab}",
              code=2, expected=("Current shell's KUBECONFIG references this entry",),
              replies=(("Delete this entry and its credential file?", "n"),))
    s.check(s.config_files() == initial, "取消删除不改变文件")
    s.command(("rm", lab), replies=(("Delete this entry and its credential file?", "y"),))
    s.cli("show", lab, code=1)
    s.check(s.config_files() == {f"{other_id}.yaml": initial[f"{other_id}.yaml"]},
            "删除仅移除指定条目及其配置")
    s.check(s.default.readlink() == managed(s, other_id), "保留另一条目的全局引用")


@scenario
def local_multi_legacy_refresh(s):
    s.shell()
    token = s.root / "token.txt"
    token.write_text(SECRET + "\n", encoding="utf-8")
    src = fixture(s.root / "multi.yaml", "blue", "green", auth={"tokenFile": "token.txt"})
    original_src = src.read_bytes()
    legacy = fixture(s.default.parent / "config-old", "old")
    original_legacy = legacy.read_bytes()
    s.default.symlink_to(legacy.name)
    s.command(("import", "--context", "blue", "--no-edit", src), code=2,
              replies=((IMPORT, "n"),), expected=("[blue]",), absent=("[green]", SECRET))
    s.check(not s.config_files(), "取消单 context 导入未写受管文件")
    s.command(("import", "--all-contexts", "--no-edit", "--group", "Team", "--tags", "lab",
               "--description", "keep me", src),
              replies=((IMPORT, "y"),), expected=("Saved 2 entries.",))
    one, two = entry_id(s, "multi/blue"), entry_id(s, "multi/green")
    files = s.config_files()
    s.check(len(files) == 2 and one != two, "多 context 各有独立 ID 和 YAML")
    for entry, context, other in ((one, "blue", "green"), (two, "green", "blue")):
        path = managed(s, entry)
        body = files[path.name]
        s.check(stat.S_IMODE(path.stat().st_mode) == 0o600 and
                f"current-context: {context}".encode() in body and
                f"name: {other}".encode() not in body and
                SECRET.encode() in body and b"tokenFile:" not in body,
                "受管 YAML 为 0600、只含所选 context，并内嵌相对引用凭据")
    s.check(SECRET.encode() not in (s.library / "kswitch.db").read_bytes(),
            "SQLite 不存合成凭据正文")
    s.check(src.read_bytes() == original_src, "多 context 导入不修改源文件")
    s.command(("import", "--no-edit", "--context", "blue", "--context", "green", src),
              expected=("No changes to write.",))
    s.check(s.config_files() == files, "重复导入不新增或改写文件")
    s.command(("import", "--legacy", "--no-edit"), replies=((IMPORT, "y"),),
              expected=("Saved 1 entries.",))
    s.check(legacy.read_bytes() == original_legacy and s.default.readlink() == Path(legacy.name),
            "旧 config-* 与原相对软链原样保留")
    token.write_text(SECRET + "-rotated\n", encoding="utf-8")
    fixture(src, "blue", "green", namespace="rotated", auth={"tokenFile": token.name})
    args = ("import", "--refresh", "--no-edit", "--context", "blue", src)
    s.command(args, code=2, replies=((IMPORT, "n"),))
    s.check(s.config_files()[f"{one}.yaml"] == files[f"{one}.yaml"], "取消刷新保留原 YAML")
    s.command(args, replies=((IMPORT, "y"),), expected=("Saved 1 entries.",))
    s.check(entry_id(s, "multi/blue") == one and b"namespace: rotated" in
            managed(s, one).read_bytes() and managed(s, two).read_bytes() == files[f"{two}.yaml"],
            "仅选定 context 原位刷新且保留 ID")
    s.cli("show", one, expected=("Team", "lab", "keep me", "rotated"))
    stable = s.config_files()
    token.rename(token.with_suffix(".missing"))
    s.command(args, code=1)
    s.check(s.config_files() == stable and s.default.readlink() == Path(legacy.name),
            "来源引用失效的刷新失败，库与原入口均不变")
    s.cli("use", "-e", one)


@scenario
def native_picker(s):
    pane = s.shell()
    import_file(s, fixture(s.root / "alpha.yaml", "alpha-context"),
                "--name", "Twin", "--group", "Platform", "--tags", "shared,blue")
    import_file(s, fixture(s.root / "beta.yaml", "beta-context"),
                "--name", "Twin", "--group", "Platform", "--tags", "shared,green")
    paths = {match: next(path for path in s.config_files() if
                         f"current-context: {match}-context".encode() in s.config_files()[path])
             for match in ("alpha", "beta")}
    first = s.start(())
    screen = s.wait(pane, "Global default · Choose a context", "Name", "API Server", "Context",
                    "alpha.example.invalid", "beta.example.invalid", screen=True)
    s.check(len(re.findall(r"(?m)Twin\s{2,}\S", screen)) == 2 and
            all(Path(path).stem not in screen for path in paths.values()),
            "同名候选以名称开头且不显示完整 ID")
    first_context = "alpha" if "alpha-context" in screen else "beta"
    other_context = "beta" if first_context == "alpha" else "alpha"
    s.keys(pane, "Down")
    s.wait(pane, f"{other_context}-context", screen=True)
    s.keys(pane, "Up")
    s.wait(pane, f"{first_context}-context", screen=True)
    s.text(pane, "green")
    filtered = s.wait(pane, "Search: green", "beta-context", screen=True)
    s.check("alpha.example.invalid" not in filtered, "按标签过滤候选")
    s.keys(pane, "Enter")
    s.finish(first)
    beta = s.library / "configs" / paths["beta"]
    alpha = s.library / "configs" / paths["alpha"]
    s.check(s.default.readlink() == beta, "全局选择命中筛选后的受管文件")
    serial = s.start(())
    s.wait(pane, "Global default · Choose a context", "API Server", screen=True)
    s.text(pane, "beta.example")
    filtered = s.wait(pane, "beta.example.invalid", screen=True)
    s.check("alpha.example.invalid" not in filtered, "按 API 地址筛选候选")
    s.keys(pane, "Escape")
    s.finish(serial, code=2)
    serial = s.start(("Twin",))
    s.wait(pane, "Global default · Choose a context", screen=True)
    s.keys(pane, "Escape")
    s.finish(serial, code=2)
    s.check(s.default.readlink() == beta, "Esc 取消不改变全局软链")
    s.language("zh-CN")
    serial = s.start(f"kubenav -e Twin > {shlex.quote(str(s.root / 'selection'))}")
    s.wait(pane, "当前会话", "上下文", screen=True)
    s.text(pane, "blue")
    s.wait(pane, "blue", "alpha-context", screen=True)
    s.keys(pane, "Enter")
    s.finish(serial)
    s.check((s.root / "selection").read_bytes() == os.fsencode(alpha) + b"\n" and
            s.default.readlink() == beta, "会话选择 stdout 仅含路径，且不切换全局")
    s.language("en")
    fallback = s.cli("-e", "Twin", stdin=b"1\n", expected=("1. Twin", "2. Twin"))
    candidates = {os.fsencode(s.library / "configs" / path) + b"\n" for path in paths.values()}
    s.check(fallback.stdout in candidates,
            "编号回退同样只在 stdout 返回候选路径")


@scenario
def zsh_sessions_protocol(s):
    alpha, beta = s.shell("alpha"), s.shell("beta")
    for name in ("alpha", "beta", "global"):
        import_file(s, fixture(s.root / f"{name}.yaml", f"context-{name}", namespace=f"ns-{name}"))
    ids = {name: entry_id(s, name) for name in ("alpha", "beta", "global")}
    paths = {name: managed(s, entry) for name, entry in ids.items()}
    files = s.config_files()
    s.cli("global", expected=("Global default: global",))
    for pane in (alpha, beta):
        s.command(f"source {shlex.quote(str(PLUGIN))}", pane=pane)
    s.language("zh-CN")
    s.command(("-e", "alpha"), pane=alpha, expected=("已切换当前会话：",))
    s.language("en")
    s.command(("use", "--env", "beta"), pane=beta, expected=("Switched (env):",))
    for name in ("alpha", "beta", "global"):
        s.cli("use", ids[name])
    s.check(s.default.readlink() == paths["global"], "第三个全局选择独立于两个 zsh")
    for pane in (alpha, beta):
        target = shlex.quote(str(paths[pane]))
        s.command(f"[[ $KUBECONFIG == {target} ]] && _kubenav_prompt && "
                  f"[[ $KUBE_PS1_CLUSTER == {pane} && $KUBE_PS1_CONTEXT == context-{pane}"
                  f" && $KUBE_PS1_NAMESPACE == ns-{pane} ]] && print -r -- 'session and prompt preserved'",
                  pane=pane, expected=("session and prompt preserved",))
        s.command(("-e", "missing"), pane=pane, code=1)
        s.command(f"[[ $KUBECONFIG == {target} ]]", pane=pane)
    s.check(s.config_files() == files, "反复切换未新增或改写受管文件")

    # 在 zsh 中调用真实补全函数，替换 compadd 以核对它提交给补全系统的候选。
    s.command("(autoload -Uz compinit; compinit -D -i; "
              f"source {shlex.quote(str(PLUGIN))}; [[ ${{_comps[kubenav]}} == _kubenav_complete ]] && "
              "function compadd() { offered+=(\"$@\"); }; words=(kubenav ''); CURRENT=2; "
              "_kubenav_complete && (( ${offered[(Ie)restore]} && ${offered[(Ie)--env]} "
              "&& ${offered[(Ie)alpha]} )); offered=(); words=(kubenav current --); CURRENT=3; "
              "_kubenav_complete && (( ${offered[(Ie)--get-config-name]} && ${offered[(Ie)--get-context]}"
              " && ${offered[(Ie)--get-user]} && ${offered[(Ie)--get-cluster]} )))", pane=alpha)
    complete = "".join(f"{entry}\n{name}\n" for name, entry in
                       sorted(ids.items(), key=lambda item: item[1])).encode()
    for language in ("en", "zh-CN"):
        s.language(language)
        plain(s.cli("use", "-e", ids["alpha"]), os.fsencode(paths["alpha"]) + b"\n", s,
              f"{language} -e 输出原始路径字节")
        plain(s.cli("current", "--prompt"), b"global\ncontext-global\nns-global\n", s,
              f"{language} current --prompt 输出既有字段与顺序")
        plain(s.cli("__complete"), complete, s, f"{language} __complete 输出无诊断的 ID/名称对")
    s.language("en")
    wrapper = s.cli("-e", "alpha", env={"_KSWITCH_ZSH_WRAPPER": "1"})
    plain(wrapper, b"KSWITCH-ENV Switched (env): " + os.fsencode(paths["alpha"]) + b"\n" +
          os.fsencode(paths["alpha"]) + b"\n", s, "包装协议头和原始路径分行")
    for field, value in (("config-name", "global"), ("context", "context-global"),
                         ("user", "fixture-user"), ("cluster", "fixture-cluster")):
        plain(s.cli("current", f"--get-{field}"), (value + "\n").encode(), s,
              f"getter {field} 仅输出一行")
    s.cli("current", "--get-user", "--get-context", code=1)
    outside = fixture(s.root / "outside.yaml", "outside-context", auth={},
                      server="https://127.0.0.1:1")
    external = {"KUBECONFIG": f"{outside}{os.pathsep}{paths['alpha']}"}
    plain(s.cli("current", "--get-config-name", env=external), b"outside-context\n", s,
          "库外 context 名称及 KUBECONFIG 合并顺序优先于默认")
    plain(s.cli("current", "--get-user", env=external), b"\n", s, "未配置用户时输出空行")
    import_file(s, fixture(s.root / "reserved.yaml", "reserved"), "--name", "current")
    import_file(s, fixture(s.root / "literal.yaml", "literal"), "--name=--literal")
    plain(s.cli("current", "--get-context"), b"context-global\n", s, "子命令优先于同名条目")
    s.cli("use", "--", "--literal", expected=("Global default: --literal",))


def select_search(s, pane, query):
    s.keys(pane, "/")
    s.wait(pane, "Search names, groups and tags", screen=True)
    s.input(pane, query)
    s.wait(pane, f"Search: {query}", screen=True)


def dismiss_message(s, pane):
    s.keys(pane, "Enter")
    s.wait(pane, "/ Search", screen=True, missing=("Enter / Esc Close",))


def exec_fixture(s, name, *contexts):
    marker = s.root / "exec-called"
    sentinel = s.root / "auth-sentinel"
    sentinel.write_text(f"#!/bin/sh\n: > {shlex.quote(str(marker))}\nexit 91\n", encoding="utf-8")
    sentinel.chmod(0o700)
    src = fixture(s.root / name, *contexts, auth={"exec": {
        "apiVersion": "client.authentication.k8s.io/v1", "command": str(sentinel),
        "interactiveMode": "Never"}})
    return src, marker


@scenario
def tui_shared(s):
    pane = s.shell()
    seed, marker = exec_fixture(s, "seed.yaml", "seed-context")
    import_file(s, seed, "--name", "Seed", "--group", "Core")
    candidate, _ = exec_fixture(s, "candidate file.yaml", "first-context", "second-context")
    original = candidate.read_bytes()
    command = s.start(("tui",))
    s.wait(pane, "KubeNav", "Context library", "1/1 contexts", "Seed", screen=True)
    s.keys(pane, "Enter")
    s.wait(pane, "Context details", "seed-context", "fixture-cluster", screen=True)
    dismiss_message(s, pane)
    for confirm in (False, True):
        s.keys(pane, "a")
        s.wait(pane, "Import source", "Local kubeconfig file", screen=True)
        s.keys(pane, "Enter")
        s.wait(pane, "Local kubeconfig path", screen=True)
        s.input(pane, str(candidate))
        s.wait(pane, "Select contexts", "✓ first-context", "□ second-context", screen=True)
        s.keys(pane, "Space", "Down", "Space")
        s.wait(pane, "□ first-context", "✓ second-context", screen=True)
        s.keys(pane, "Enter")
        s.wait(pane, "Management info · second-context", screen=True)
        s.keys(pane, "C-u")
        s.text(pane, "Lab")
        for text in ("West", "blue", "synthetic import"):
            s.keys(pane, "Tab")
            s.text(pane, text)
        s.keys(pane, "Tab", "Enter")
        s.wait(pane, "Import preview", "add: Lab", "Cancel", screen=True)
        s.cli("show", "Lab", code=1)
        if confirm:
            s.keys(pane, "Down")
        s.keys(pane, "Enter")
        if not confirm:
            s.wait(pane, "1/1 contexts", "/ Search", screen=True, missing=("Import preview",))
            s.cli("show", "Lab", code=1)
    s.wait(pane, "Saved 1 entries", "2/2 contexts", screen=True)
    dismiss_message(s, pane)
    lab_id = entry_id(s, "Lab")
    s.cli("show", lab_id, expected=("second-context", "West", "blue", "synthetic import"))
    s.check(candidate.read_bytes() == original and not marker.exists(),
            "TUI 导入保留源文件且不执行认证程序")

    select_search(s, pane, "blue")
    s.wait(pane, "1/2 contexts", "Lab", screen=True)
    s.keys(pane, "x", "g")
    s.wait(pane, "Filter by exact group", screen=True)
    s.input(pane, "West")
    s.wait(pane, "Group: West", "1/2 contexts", screen=True)
    s.keys(pane, "s")
    s.wait(pane, "Filter by exact probe status", "not probed", screen=True)
    s.keys(pane, "Down", "Enter")
    s.wait(pane, "Probe: not probed", "1/2 contexts", screen=True)
    s.keys(pane, "e")
    s.wait(pane, "Management info · second-context", "synthetic import", screen=True)
    s.keys(pane, "C-u")
    s.text(pane, "Renamed")
    s.keys(pane, "Tab", "Tab", "Tab", "Tab", "Enter")
    s.wait(pane, "Save management info", "Cancel", screen=True)
    s.keys(pane, "Down", "Enter")
    s.wait(pane, "Done.", "Renamed", screen=True)
    dismiss_message(s, pane)
    s.cli("show", lab_id, expected=("Renamed", "synthetic import"))
    s.keys(pane, "u")
    s.wait(pane, "Global switch", "Global default: Renamed", screen=True)
    dismiss_message(s, pane)
    plain(s.cli("current", "--get-context"), b"second-context\n", s,
          "CLI 当前配置随 TUI 切换")
    s.keys(pane, "d")
    s.wait(pane, "global default; switch it before deleting", screen=True)
    dismiss_message(s, pane)
    s.keys(pane, "p")
    s.wait(pane, "K8S VERSION", "IDENTITY", "REVIEW API", "external authentication required",
           "Enter / Esc Close", screen=True)
    dismiss_message(s, pane)
    s.cli("show", lab_id, expected=("external authentication required",))
    s.check(not marker.exists(), "TUI 探测仅记录需要外部认证，不执行程序")

    s.keys(pane, "x")
    s.wait(pane, "2/2 contexts", screen=True)
    select_search(s, pane, "Seed")
    s.keys(pane, "u")
    s.wait(pane, "Global default: Seed", screen=True)
    dismiss_message(s, pane)
    s.keys(pane, "x")
    s.wait(pane, "2/2 contexts", screen=True)
    select_search(s, pane, "Renamed")
    for confirm in (False, True):
        s.keys(pane, "d")
        s.wait(pane, "Delete Renamed", "Cancel", screen=True)
        if confirm:
            s.keys(pane, "Down")
        s.keys(pane, "Enter")
        if not confirm:
            s.wait(pane, "Search: Renamed", "1/2 contexts", screen=True, missing=("Delete Renamed",))
            s.cli("show", lab_id)
    s.wait(pane, "Done.", "0/1 contexts", screen=True)
    s.cli("show", lab_id, code=1)
    s.check(not managed(s, lab_id).exists() and len(s.config_files()) == 1, "TUI 仅删除指定受管文件")
    dismiss_message(s, pane)
    s.keys(pane, "q")
    s.finish(command)


class ProbeAPI(BaseHTTPRequestHandler):
    def log_message(self, *_args):
        pass

    def respond(self, status, body):
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        try:
            self.wfile.write(json.dumps(body).encode())
        except OSError:
            # 超时用例会在响应前离开。
            pass

    def record(self, expected_path, valid=True):
        credential = self.headers.get("Authorization", "")
        prefix = f"Bearer {SECRET}-"
        label = credential.removeprefix(prefix) if credential.startswith(prefix) else ""
        with self.server.lock:
            self.server.requests.append((label, self.command, self.path, valid and self.path == expected_path))
        return label

    def do_GET(self):
        label = self.record("/version")
        self.respond(200, {"gitVersion": "v1.27.10" if label in ("legacy", "unsupported") else "v1.35.7"})

    def do_POST(self):
        body = self.rfile.read(int(self.headers.get("Content-Length", "0")))
        version = {REVIEW_PATH: "v1", REVIEW_BETA_PATH: "v1beta1",
                   REVIEW_ALPHA_PATH: "v1alpha1"}.get(self.path)
        expected = {**REVIEW, "apiVersion": f"authentication.k8s.io/{version}"}
        label = self.record(self.path, version is not None and json.loads(body) == expected and
                            self.headers.get("Content-Type") == "application/json")
        if label == "slow":
            time.sleep(1.8)
        if (label == "unsupported" or (label == "legacy" and version != "v1beta1") or
                (label == "alpha-only" and version != "v1alpha1")):
            self.respond(404, {"kind": "Status"})
            return
        if label == "bad-response":
            self.respond(201, {"kind": "Status"})
            return
        status = {"denied": 401, "forbidden": 403, "server-error": 503}.get(label, 201)
        self.respond(status, {"kind": "SelfSubjectReview",
                              "status": {"userInfo": {"username": "fixture-user"}}})


@scenario
def namespace_switch(s):
    openssl = shutil.which("openssl")
    s.check(openssl is not None, "找到用于生成一次性回环 TLS 证书的 openssl")
    cert, key, config = s.root / "cert.pem", s.root / "key.pem", s.root / "openssl.cnf"
    config.write_text("[req]\nprompt=no\ndistinguished_name=dn\nx509_extensions=ext\n"
                      "[dn]\nCN=127.0.0.1\n[ext]\nsubjectAltName=IP:127.0.0.1\n",
                      encoding="utf-8")
    result = subprocess.run([openssl, "req", "-x509", "-newkey", "rsa:2048", "-nodes",
                             "-days", "1", "-config", str(config), "-out", str(cert),
                             "-keyout", str(key)], env=s.env, cwd=s.root, capture_output=True,
                            stdin=subprocess.DEVNULL, timeout=10)
    s.check(result.returncode == 0, "创建只在本次回环服务使用的 TLS 证书")
    cluster = {"certificate-authority-data": base64.b64encode(cert.read_bytes()).decode()}
    tls = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    tls.load_cert_chain(cert, key)
    with ThreadingHTTPServer(("127.0.0.1", 0), NamespaceAPI) as api:
        api.socket = tls.wrap_socket(api.socket, server_side=True)
        api.requests, api.lock = [], threading.Lock()
        worker = threading.Thread(target=api.serve_forever, daemon=True)
        worker.start()
        try:
            namespace_cases(s, api, cluster)
        finally:
            api.shutdown()
            worker.join(timeout=2)


class NamespaceAPI(BaseHTTPRequestHandler):
    def log_message(self, *_args):
        pass

    def do_GET(self):
        credential = self.headers.get("Authorization", "")
        with self.server.lock:
            self.server.requests.append((credential, self.path))
        if self.path.startswith("/api/v1/namespaces"):
            if credential.endswith("-slow"):
                time.sleep(2)
            body = {"items": [{"metadata": {"name": name}} for name in
                              ("apps", "default", "kube-system", "team-a")]}
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.end_headers()
            try:
                self.wfile.write(json.dumps(body).encode())
            except OSError:
                pass
        else:
            self.send_response(404)
            self.end_headers()


def namespace_cases(s, api, cluster):
    pane = s.shell()
    server = f"https://127.0.0.1:{api.server_port}"
    lab = fixture(s.root / "lab.yaml", "lab-context", namespace="default", server=server, cluster=cluster)
    import_file(s, lab, "--name", "Lab")
    lab_id = entry_id(s, "Lab")
    s.cli("use", "Lab")

    def request_count():
        with api.lock:
            return len(api.requests)

    begin = request_count()
    s.cli("ns", "team-a", expected=("Switched namespace to team-a (Lab)",))
    s.cli("current", expected=("Namespace: team-a",))
    content = managed(s, lab_id).read_text(encoding="utf-8")
    s.check("namespace: team-a" in content and entry_id(s, "Lab") == lab_id,
            "命名空间持久化到受管 YAML，条目 ID 不变")

    other = fixture(s.root / "other.yaml", "other-context", namespace="staging",
                    server="https://127.0.0.1:1")
    import_file(s, other, "--name", "Other")

    serial = s.start(("ns",))
    menu = s.wait(pane, "Choose a namespace", "apps", "kube-system", "team-a", screen=True)
    row = next(line for line in menu.splitlines() if "team-a" in line)
    s.check("*" in row and "staging" not in menu,
            "在线候选以服务端为准，且标记当前命名空间")
    s.text(pane, "apps")
    s.wait(pane, "Search: apps", "apps", screen=True)
    s.keys(pane, "Enter")
    s.wait(pane, "Switched namespace to apps (Lab)", screen=True)
    s.finish(serial)
    with api.lock:
        seen = api.requests[begin:]
    s.check(bool(seen) and all(path.startswith("/api/v1/namespaces") for _, path in seen) and
            all(credential.startswith("Bearer " + SECRET) for credential, _ in seen),
            "在线候选使用当前凭据，且只请求命名空间接口")
    s.cli("current", expected=("Namespace: apps",))
    s.check("namespace: apps" in managed(s, lab_id).read_text(encoding="utf-8"),
            "选择器确认同样写回受管条目")

    s.cli("ns", "Bad_Name", code=1, expected=("must be lowercase",))
    s.check("namespace: apps" in managed(s, lab_id).read_text(encoding="utf-8"),
            "非法名称被拒绝且不改配置")

    offline, marker = exec_fixture(s, "exec.yaml", "exec-context")
    import_file(s, offline, "--name", "Exec")
    s.cli("use", "Exec")
    begin = request_count()
    serial = s.start(("ns",))
    s.wait(pane, "Server namespaces unavailable (external authentication required)",
           "Choose a namespace", "staging", screen=True)
    s.text(pane, "staging")
    s.keys(pane, "Enter")
    s.wait(pane, "Switched namespace to staging (Exec)", screen=True)
    s.finish(serial)
    s.check(request_count() == begin and not marker.exists(),
            "exec 认证条目离线兜底并说明原因，且不执行认证程序")
    s.cli("current", expected=("Namespace: staging",))

    slow = fixture(s.root / "slow.yaml", "slow-context", namespace="default",
                   server=server, cluster=cluster, auth={"token": f"{SECRET}-slow"})
    import_file(s, slow, "--name", "Slow")
    s.cli("use", "Slow")
    begin = time.monotonic()
    serial = s.start(("ns",))
    s.wait(pane, "Loading namespaces from the server…", "Choose a namespace", screen=True)
    latency = time.monotonic() - begin
    s.check(latency < 1.0, f"加载提示在 {latency * 1000:.0f}ms 内出现")
    loaded = s.wait(pane, "team-a", screen=True)
    s.check("Server namespaces unavailable" not in loaded and "staging" not in loaded,
            "服务端列表到达后替换本地候选并移除加载提示")
    s.keys(pane, "Escape")
    s.finish(serial, code=2)
    s.cli("current", expected=("Namespace: default",))

    outside = fixture(s.root / "outside.yaml", "outside-context", namespace="default",
                      server=server, cluster=cluster)
    original = outside.read_bytes()
    s.cli("ns", "apps", env={"KUBECONFIG": str(outside)}, code=1,
          expected=("not a managed entry",))
    s.check(outside.read_bytes() == original, "库外配置拒绝命名空间切换且文件不变")


@scenario
def probe_loopback(s):
    openssl = shutil.which("openssl")
    s.check(openssl is not None, "找到用于生成一次性回环 TLS 证书的 openssl")
    cert, key, config = s.root / "cert.pem", s.root / "key.pem", s.root / "openssl.cnf"
    config.write_text("[req]\nprompt=no\ndistinguished_name=dn\nx509_extensions=ext\n"
                      "[dn]\nCN=127.0.0.1\n[ext]\nsubjectAltName=IP:127.0.0.1\n",
                      encoding="utf-8")
    result = subprocess.run([openssl, "req", "-x509", "-newkey", "rsa:2048", "-nodes",
                             "-days", "1", "-config", str(config), "-out", str(cert),
                             "-keyout", str(key)], env=s.env, cwd=s.root, capture_output=True,
                            stdin=subprocess.DEVNULL, timeout=10)
    s.check(result.returncode == 0, "创建只在本次回环服务使用的 TLS 证书")
    cluster = {"certificate-authority-data": base64.b64encode(cert.read_bytes()).decode()}
    tls = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    tls.load_cert_chain(cert, key)
    with ThreadingHTTPServer(("127.0.0.1", 0), ProbeAPI) as api:
        api.socket = tls.wrap_socket(api.socket, server_side=True)
        api.requests, api.lock = [], threading.Lock()
        worker = threading.Thread(target=api.serve_forever, daemon=True)
        worker.start()
        try:
            probe_cases(s, api, cluster)
        finally:
            api.shutdown()
            worker.join(timeout=2)


def probe_cases(s, api, cluster):
    s.shell()
    server = f"https://127.0.0.1:{api.server_port}"
    for label in ("allowed", "denied", "forbidden", "slow", "tls"):
        import_file(s, fixture(s.root / f"{label}.yaml", label, server=server,
                               cluster=cluster if label != "tls" else {},
                               auth={"token": f"{SECRET}-{label}"}))
    allowed = entry_id(s, "allowed")

    def request_count():
        with api.lock:
            return len(api.requests)

    def verify_requests(begin, *labels):
        with api.lock:
            requests = Counter(api.requests[begin:])
        expected = Counter((label, method, path, True) for label in labels
                           for method, path in (("GET", "/version"), ("POST", REVIEW_PATH)))
        s.check(requests == expected,
                f"核对回环版本、身份检查的请求路径和协议（{len(expected)} 条）")

    version = "v1.35.7"

    def probe_table(output):
        lines = [[cell.strip() for cell in line.split("│")[1:-1]]
                 for line in output.splitlines() if "│" in line]
        header = lines[0] if lines else []
        return header, {row[0]: row for row in lines[1:]}

    header, rows = probe_table(s.command(("probe", "--timeout", "1s", allowed)))
    s.check(header == ["NAME", "K8S VERSION", "STATUS", "IDENTITY", "REVIEW API"] and
            rows.get("allowed") == ["allowed", version, "available", "identity verified", "v1:201"],
            "单条探测表格显示服务可用性与身份附注")
    verify_requests(0, "allowed")
    s.cli("use", allowed)
    begin = request_count()
    s.command(("probe", "--timeout", "1s"), expected=("available", version))
    verify_requests(begin, "allowed")
    begin = request_count()
    output = s.command(("probe", "--all", "--timeout", "700ms"), code=1)
    header, rows = probe_table(output)
    s.check(header == ["NAME", "K8S VERSION", "STATUS", "IDENTITY", "REVIEW API"] and
            sum(line.startswith("╞") for line in output.splitlines()) == 1,
            "批量探测使用一个盒框表头")
    for label, service, identity in (
        ("allowed", "available", "identity verified"),
        ("denied", "available", "authentication failed"),
        ("forbidden", "available", "permission denied"),
        ("slow", "available", "timeout"),
        ("tls", "TLS error", "TLS error"),
    ):
        row = rows.get(label, [])
        s.check(len(row) == 5 and row[2] == service and row[3] == identity,
                f"批量输出中 {label} 服务状态与身份分类正确")
    verify_requests(begin, "allowed", "denied", "forbidden", "slow")
    begin = request_count()
    s.command(("ls", "--status", "available"), expected=("denied", "forbidden", "slow", "v1.35.7"),
              absent=("tls",))
    s.command(("show", allowed), expected=("available", "v1.35.7"))
    verify_requests(begin)
    library_before = s.config_files()
    outside = fixture(s.root / "outside.yaml", "outside", server=server, cluster=cluster,
                      auth={"token": f"{SECRET}-outside"})
    s.cli("probe", env={"KUBECONFIG": str(outside)}, expected=("available", version))
    s.check(s.config_files() == library_before, "库外探测不落库")
    verify_requests(begin, "outside")
    begin = request_count()
    source = fixture(s.root / "allowed.yaml", "allowed", server=server, cluster=cluster,
                     namespace="refreshed", auth={"token": f"{SECRET}-allowed"})
    s.command(("import", "--no-edit", "--refresh", source), replies=((IMPORT, "y"),),
              expected=("Saved 1 entries.",))
    s.cli("show", allowed, expected=("not probed", "refreshed"), absent=("v1.35.7",))
    verify_requests(begin)
    for label, identity, reviews, detail, known in (
        ("legacy", "identity verified", [REVIEW_PATH, REVIEW_BETA_PATH], "v1:404 → v1beta1:201",
         "v1.27.10"),
        ("alpha-only", "identity verified", [REVIEW_PATH, REVIEW_BETA_PATH, REVIEW_ALPHA_PATH],
         "v1:404 → v1beta1:404 → v1alpha1:201", version),
        ("unsupported", "identity review API unavailable",
         [REVIEW_PATH, REVIEW_BETA_PATH, REVIEW_ALPHA_PATH],
         "v1:404 → v1beta1:404 → v1alpha1:404", "v1.27.10"),
        ("bad-response", "invalid identity review response", [REVIEW_PATH], "v1:201", version),
        ("server-error", "identity review server error", [REVIEW_PATH], "v1:503", version),
    ):
        import_file(s, fixture(s.root / f"{label}.yaml", label, server=server, cluster=cluster,
                               auth={"token": f"{SECRET}-{label}"}))
        begin = request_count()
        header, rows = probe_table(s.command(("probe", label), expected=(known,)))
        s.check(rows.get(label) == [label, known, "available", identity, detail],
                f"{label} 服务可用且身份检查作为附注")
        with api.lock:
            requests = api.requests[begin:].copy()
        s.check([row[2] for row in requests if row[1] == "POST"] == reviews and
                sum(row[2] == "/version" for row in requests) == 1 and
                all(row[0] == label and row[3] for row in requests),
                f"{label} 的探测路径、回退顺序和请求版本正确")
    s.cli("use", "unsupported")
    s.language("zh-CN")
    result = s.cli("probe")
    header, rows = probe_table(result.stdout.decode())
    s.check(header == ["名称", "Kubernetes 版本", "状态", "身份检查", "检查接口"] and
            rows.get("unsupported", [])[2:] == ["可用", "身份检查接口不可用",
                                                "v1:404 → v1beta1:404 → v1alpha1:404"] and
            result.stderr == b"" and
            all(line.startswith(("┌", "╞", "└", "│"))
                for line in result.stdout.decode().splitlines() if line.strip()),
            "中文探测以服务可用为准，身份接口缺失不报错，且标准输出只有表格")
    s.cli("ls", "--status", "可用", expected=("unsupported",), absent=("tls",))

@scenario
def fake_ssh(s):
    remote = fixture(s.root / "remote.yaml", "remote", auth={"tokenFile": "../auth/token.txt"})
    token = s.root / "remote-token"
    token.write_text(SECRET + "\n", encoding="utf-8")
    anchor = fixture(s.default.parent / "config-anchor", "anchor")
    s.default.symlink_to(anchor.name)
    requested = "fixture dir/set's/config"
    paths = {requested: str(remote), "fixture dir/auth/token.txt": str(token)}
    calls = s.root / "ssh-calls.jsonl"
    script = s.root / "fake-ssh.py"
    script.write_text(
        "import json, shlex, sys\n"
        "from pathlib import Path\n"
        f"files = {paths!r}\n"
        f"log = Path({str(calls)!r})\n"
        "assert sys.argv[1:7] == ['-T', '-o', 'BatchMode=yes', '-o', 'ConnectTimeout=10', '--']\n"
        "assert len(sys.argv) == 9\n"
        "host, command = sys.argv[7:]\n"
        "tool, redirect, path = shlex.split(command)\n"
        "assert (tool, redirect) == ('cat', '<')\n"
        "assert command == \"cat < '\" + path.replace(\"'\", \"'\\\\''\") + \"'\"\n"
        "with log.open('a') as out:\n"
        "    print(json.dumps([host, path]), file=out)\n"
        "if host == 'fixture-broken':\n"
        "    print('synthetic stderr to be suppressed', file=sys.stderr)\n"
        "    sys.exit(255)\n"
        "assert host == 'fixture-host' and path in files\n"
        "sys.stdout.buffer.write(Path(files[path]).read_bytes())\n",
        encoding="utf-8",
    )
    ssh = s.bin_dir / "ssh"
    ssh.write_text(f"#!/bin/sh\nexec {shlex.quote(sys.executable)} {shlex.quote(str(script))} \"$@\"\n",
                   encoding="utf-8")
    ssh.chmod(0o700)
    # 找不到模拟 ssh 时也不能回退到系统 ssh。
    s.env["PATH"] = str(s.bin_dir)
    s.shell()
    s.command('[[ $(command -v ssh) == "$PATH/ssh" ]]')
    args = ("import", "--no-edit", "--ssh", "fixture-host", "--remote-path", f"~/{requested}",
            "--name", "via-ssh")
    s.command(args, code=2, replies=((IMPORT, "n"),), absent=(SECRET,))
    s.check(not s.config_files(), "取消 SSH 导入不写受管配置")
    s.command(args, replies=((IMPORT, "y"),), expected=("Saved 1 entries.",), absent=(SECRET,))
    files = s.config_files()
    s.check(len(files) == 1 and all(SECRET.encode() in body and b"tokenFile:" not in body
                                   for body in files.values()), "模拟远端相对凭据引用已解析并内嵌")
    s.command(args, expected=("No changes to write.",))
    s.command(("import", "--no-edit", "--ssh", "fixture-broken"), code=1,
              expected=("SSH read failed",), absent=("synthetic stderr to be suppressed",))
    s.check(s.config_files() == files and s.default.readlink() == Path(anchor.name),
            "重复/失败 SSH 导入保留库与之前的默认入口")
    seen = Counter(tuple(json.loads(line)) for line in calls.read_text(encoding="utf-8").splitlines())
    expected = Counter([("fixture-host", path) for path in paths] * 3 +
                       [("fixture-broken", "/root/.kube/config")])
    s.check(seen == expected, "模拟 ssh 核对非交互参数、远端路径转义及读取次数")


@scenario
def backup_restore(s):
    pane = s.shell()
    source, marker = exec_fixture(s, "seed.yaml", "archive-context")
    import_file(s, source, "--name", "Seed", "--group", "Core", "--tags", "backup,lab",
                "--description", "archive note")
    import_file(s, fixture(s.root / "other.yaml", "other-context"), "--name", "Other")
    seed = entry_id(s, "Seed")
    s.cli("probe", seed, code=1, expected=("external authentication required",))
    s.cli("use", seed)
    default, files = s.default.readlink(), s.config_files()
    archive = s.root / "backup bundle.tar.gz"
    canceled, recovered = s.root / "canceled", s.root / "restored library"
    corrupt, rejected = s.root / "corrupt.tar.gz", s.root / "rejected"
    command = s.start(("tui",))
    s.wait(pane, "Context library", "2/2 contexts", screen=True)
    s.keys(pane, "b")
    s.wait(pane, "Backup output path", screen=True)
    s.input(pane, str(archive))
    s.wait(pane, "Backup saved", screen=True)
    dismiss_message(s, pane)
    saved = archive.read_bytes()
    s.check(bool(saved) and stat.S_IMODE(archive.stat().st_mode) == 0o600, "备份非空且权限为 0600")
    s.cli("backup", archive, code=1)
    s.check(archive.read_bytes() == saved, "拒绝覆盖同名备份")
    s.cli("restore", "--to", canceled, archive, stdin=b"n\n", code=2, expected=("Entries: 2",))
    s.cli("restore", archive, code=1, expected=("not empty",))
    corrupt.write_bytes(saved[:len(saved) // 2])
    s.cli("restore", "--to", rejected, corrupt, stdin=b"y\n", code=1)
    s.check(not canceled.exists() and not rejected.exists() and s.config_files() == files,
            "取消、损坏和非空库拒绝均不发布或覆盖配置")
    preferences = s.settings.read_bytes()
    s.keys(pane, "r")
    s.wait(pane, "Backup input path", screen=True)
    s.input(pane, str(archive))
    s.wait(pane, "Destination library", screen=True)
    s.input(pane, str(recovered))
    s.wait(pane, "Restore preview", "Entries: 2", "Cancel", screen=True)
    s.check(not recovered.exists(), "TUI 恢复预览未发布目标库")
    s.keys(pane, "Down", "Enter")
    s.wait(pane, "Restored library:", screen=True)
    dismiss_message(s, pane)
    s.keys(pane, "q")
    s.finish(command)
    env = {"KUBENAV_HOME": str(recovered)}
    s.check(s.config_files(recovered) == files and entry_id(s, "Seed", env) == seed,
            "恢复目录保留 ID 及逐字节相同 YAML")
    s.cli("show", seed, env=env, expected=("archive note", "Core", "backup,lab",
                                         "external authentication required"))
    s.check(s.default.readlink() == default and s.settings.read_bytes() == preferences
            and not (recovered / "config.json").exists() and not marker.exists(),
            "备份恢复不改全局入口或偏好，且未执行认证程序")


@scenario
def historical_cli_protocol(s):
    s.shell()
    for label in ("first", "second"):
        import_file(s, fixture(s.root / f"{label}.yaml", f"{label}-context"), binary=s.baseline)
    first = entry_id(s, "first")
    s.check(entry_id(s, "first", {"KUBENAV_HOME": "", "KSWITCH_HOME": str(s.library)}) == first,
            "当前版通过旧环境变量读取同一个条目")
    s.cli("use", "first", binary=s.baseline)
    cases = [
        (("-e", first), 0, None, {}),
        (("use", "--env", "second"), 0, None, {"_KSWITCH_ZSH_WRAPPER": "1"}),
        (("__complete",), 0, None, {}),
        (("current", "--prompt"), 0, None, {}),
        (("use", "missing"), 1, None, {}),
        (("rm", "second"), 2, b"n\n", {}),
    ]
    before = s.config_files()
    for args, code, stdin, env in cases:
        old = s.cli(*args, binary=s.baseline, code=code, stdin=stdin, env=env)
        new = s.cli(*args, code=code, stdin=stdin, env=env)
        if code == 0:
            s.check(old.stdout == new.stdout and old.stderr == new.stderr == b"",
                    f"旧版和当前版的 {args[0]} 协议逐字节一致")
        else:
            preview, prefix, diagnostic = old.stderr.rpartition(b"kswitch: ")
            s.check(old.stdout == new.stdout and prefix and
                    new.stderr == preview + b"kubenav: " + diagnostic,
                    f"{args[0]} 的失败输出仅改变命令名前缀")
    s.check(s.config_files() == before and s.default.readlink() == managed(s, first),
            "旧库读取和取消操作不改变条目或原默认")
