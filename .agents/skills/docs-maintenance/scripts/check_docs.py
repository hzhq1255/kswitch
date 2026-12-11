#!/usr/bin/env python3
"""校验 docs/ 的索引完整性和相对链接。

检查项：
1. reference/cli、reference/modules、guides 下的页面都登记在各自索引中；
2. docs/ 内的相对 Markdown 链接可以解析到真实文件；
3. 契约页和手册带有「核对基准」。

只做结构与可解析性检查，不判断内容是否与实现一致。
"""

from __future__ import annotations

import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[4]
DOCS = ROOT / "docs"

# 子目录 -> 索引文件
INDEXED_DIRS = {
    DOCS / "reference" / "cli": DOCS / "reference" / "README.md",
    DOCS / "reference" / "modules": DOCS / "reference" / "README.md",
    DOCS / "guides": DOCS / "guides" / "README.md",
}

# 需要标注核对基准的目录
BASELINE_DIRS = [DOCS / "reference" / "cli", DOCS / "reference" / "modules", DOCS / "guides"]

LINK_RE = re.compile(r"\[[^\]]*\]\(([^)\s]+)(?:\s+\"[^\"]*\")?\)")
SCHEME_RE = re.compile(r"^[a-zA-Z][a-zA-Z0-9+.-]*:")


def markdown_files(base: Path) -> list[Path]:
    return sorted(p for p in base.rglob("*.md") if p.is_file())


def strip_target(target: str) -> str:
    target = target.split("#", 1)[0]
    return target.split("?", 1)[0].strip()


def check_links(errors: list[str]) -> None:
    for page in markdown_files(DOCS):
        text = page.read_text(encoding="utf-8")
        for raw in LINK_RE.findall(text):
            target = strip_target(raw)
            if not target or SCHEME_RE.match(target) or target.startswith("/"):
                continue
            resolved = (page.parent / target).resolve()
            if not resolved.exists():
                errors.append(f"{page.relative_to(ROOT)}: 链接不存在 -> {raw}")


def check_indexes(errors: list[str]) -> None:
    for directory, index in INDEXED_DIRS.items():
        if not directory.is_dir():
            continue
        if not index.is_file():
            errors.append(f"{index.relative_to(ROOT)}: 缺少索引文件")
            continue
        index_text = index.read_text(encoding="utf-8")
        linked: set[Path] = set()
        for raw in LINK_RE.findall(index_text):
            target = strip_target(raw)
            if not target or SCHEME_RE.match(target):
                continue
            linked.add((index.parent / target).resolve())
        for page in markdown_files(directory):
            if page.name == "README.md":
                continue
            if page.resolve() not in linked:
                errors.append(f"{page.relative_to(ROOT)}: 未登记在 {index.relative_to(ROOT)}")


def check_baselines(errors: list[str]) -> None:
    for directory in BASELINE_DIRS:
        if not directory.is_dir():
            continue
        for page in markdown_files(directory):
            if page.name == "README.md":
                continue
            text = page.read_text(encoding="utf-8")
            if "核对基准：" not in text:
                errors.append(f"{page.relative_to(ROOT)}: 缺少「核对基准」")


def main() -> int:
    if not DOCS.is_dir():
        print(f"缺少文档目录：{DOCS}", file=sys.stderr)
        return 1

    errors: list[str] = []
    check_links(errors)
    check_indexes(errors)
    check_baselines(errors)

    if errors:
        for error in errors:
            print(f"ERROR {error}", file=sys.stderr)
        print(f"\n{len(errors)} 个文档问题", file=sys.stderr)
        return 1

    pages = len(markdown_files(DOCS))
    print(f"OK {pages} 个文档：链接可解析、索引完整、核对基准齐全")
    return 0


if __name__ == "__main__":
    sys.exit(main())
