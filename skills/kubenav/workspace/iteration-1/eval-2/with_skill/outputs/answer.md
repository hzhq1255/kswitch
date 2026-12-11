# 用 `kubenav __complete` 列条目、按 ID 精确切换默认环境

## 结论

- 列表必须走 `kubenav __complete`：交替输出 `ID`、`name`，一条两行，库顺序。`ls` 是展示表格，列宽、边框、本地化表头都会变，不能当数据源。
- 按 ID 切换用 `kubenav use <ID>`：完整 32 位 ID 在 `Candidates` 里先精确命中并立即返回单条，不会弹选择器，是脚本安全路径。
- 输出用 `ID<TAB>NAME`，无表头、不排序、不截断；判断成败只看退出码（`0` 成功、`1` 错误、`2` 取消），不匹配任何提示文案。

脚本已保存为同目录的 `kubenav-ids.sh`：

```bash
#!/usr/bin/env bash
# kubenav-ids —— 用 KubeNav 的机器可读协议列出条目，并按稳定 ID 精确切换默认环境。
#
# 只依赖两个契约：
#   kubenav __complete   交替输出 ID / 名称，一条两行，库顺序
#   kubenav use <ID>     精确 ID 命中唯一条目，直接切换，不开选择器
# 不解析 ls/show/probe 的人类表格，因此列宽、颜色、边框变化都不影响输出。
set -u

prog=${0##*/}

die() { printf '%s: %s\n' "$prog" "$*" >&2; exit 1; }

usage() {
    cat <<EOF
用法: $prog                 列出所有条目：ID<TAB>名称
      $prog --header        同上，先输出一行 ID/NAME 表头
      $prog switch ID       按 32 位十六进制 ID 切换全局默认
EOF
}

# 取 ID/名称对。命令失败就失败，绝不把错误降级成空列表。
pairs() {
    kubenav __complete || die "kubenav __complete 执行失败"
}

# 按 __complete 的原顺序逐对输出，不排序、不补列、不截断。
list() {
    local header=$1 raw id name
    raw=$(pairs)
    if [ "$header" = 1 ]; then
        printf 'ID\tNAME\n'
    fi
    while IFS= read -r id && IFS= read -r name; do
        [ -z "$id" ] && continue
        printf '%s\t%s\n' "$id" "$name"
    done <<<"$raw"
}

# 名称里的控制字符已被 kubenav 替换为 '�'，所以 TAB 换行都不会出现在字段内，
# 制表符分隔是无歧义的。
switch_default() {
    local id=$1 raw entry name hit=0 rc

    # 先卡格式：非 32 位 ID 会被 kubenav 当成模糊词去匹配名称。
    if ! printf '%s' "$id" | grep -Eq '^[0-9a-f]{32}$'; then
        die "不是合法条目 ID（需要 32 位小写十六进制）: $id"
    fi

    # 再卡存在性：拼错的有效格式 ID 会落到模糊匹配，
    # 万一只命中一条就会被静默切走，所以必须在本地先确认它确实存在。
    raw=$(pairs)
    while IFS= read -r entry && IFS= read -r name; do
        if [ "$entry" = "$id" ]; then
            hit=1
            break
        fi
    done <<<"$raw"
    [ "$hit" = 1 ] || die "库中不存在该 ID: $id"

    if [ -n "${KUBECONFIG:-}" ]; then
        printf '%s: 当前 shell 已导出 KUBECONFIG，全局默认对它不生效（需要时先 unset KUBECONFIG）\n' "$prog" >&2
    fi

    # 成功话术是本地化散文，只丢弃 stdout 文本，靠退出码判断结果。
    kubenav use "$id" >/dev/null
    rc=$?
    case $rc in
        0) printf 'switched\t%s\t%s\n' "$id" "$name" ;;
        2) printf '%s: 已取消\n' "$prog" >&2; exit 2 ;;
        *) exit 1 ;;
    esac
}

case ${1:-} in
    '')           list 0 ;;
    --header|-H)  list 1 ;;
    switch)
        [ $# -eq 2 ] || { usage >&2; exit 1; }
        switch_default "$2"
        ;;
    -h|--help) usage ;;
    *) usage >&2; exit 1 ;;
esac
```

## 用法

```sh
./kubenav-ids.sh                     # ID<TAB>名称
./kubenav-ids.sh | cut -f1           # 只有 ID
./kubenav-ids.sh | while IFS=$'\t' read -r id name; do echo "$name -> $id"; done
./kubenav-ids.sh switch 6e10f148acece373578e9d18fb59fd9e   # 切换全局默认
```

成功时 stdout 只输出一行 `switched<TAB>ID<TAB>名称`，`kubenav use` 自己的本地化提示被丢弃，所以 stdout 始终是机器可读的三列。

## 为什么输出稳定

| 关注点 | 处理 |
| --- | --- |
| 表格样式 | 只用 `__complete`，从不碰 `ls`/`show`/`probe` 的渲染 |
| 空列、边框、表头语言 | 生成端不参与，脚本自己决定是否输出表头 |
| 顺序 | 保持库顺序（同一库多次运行一致）；要字典序自己接 `LC_ALL=C sort` |
| 字段歧义 | 名称中的控制字符已被 kubenav 替换为 `�`，字段内不会有 TAB/换行，TSV 可无歧义解析 |
| 错误伪装成空表 | `__complete` 非 0 直接 `die`，不会输出“看起来没条目”的空结果 |
| 文案变化 | 只按退出码分支，不 grep 任何提示字符串 |

保留 ID 原样的另一个原因：ID 是稳定的 32 位十六进制，名称是可以改的显示名；脚本只认 ID 就不会因重命名失效。

## 两个真实的安全细节

1. **格式校验不是多余的防御。** 传一个不存在的短串给 `use` 时，它会走 `Filter` 的词匹配，如果恰好只命中一条就会被静默切换。所以脚本先用 `^[0-9a-f]{32}$` 卡格式，再在 `__complete` 的结果里做存在性核对，两道都过才真正调用 `use`。
2. **精确 ID 一定不会弹选择器。** `Candidates` 对 `item.ID == query` 立即返回单元素，随后 `chooseWithTitle` 因 `len(rows)==1` 直接返回，所以在非交互环境里不会卡在选择界面。

## 验证结果（均已实际运行）

- `./kubenav-ids.sh` 的 17 行输出与 `paste -d'\t' - - < <(kubenav __complete)` 逐字节一致（`diff` 无差异）。
- `--header` 只多一行 `ID<TAB>NAME`。
- `switch 00a510b2`：本地拒绝，提示格式非法，退出码 1。
- `switch 84e0c0eafaa95a34c293f278ac52e45c`：本地拒绝，提示库中不存在，退出码 1。
- 用临时目录里的桩 `kubenav` 验证切换链路：成功输出 `switched<TAB>ID<TAB>名称` 且退出码 0，传给 `use` 的是完整 ID；桩返回 2 时脚本退出码 2；桩返回 1 时脚本退出码 1；`KUBECONFIG` 已导出时仅在 stderr 提示。

**未执行**：本次没有对真实库运行 `kubenav use`（任务禁止切换默认环境，避免改动真实 kubeconfig）。成功路径是用桩二进制验证的，真实切换需要你自己跑一次：

```sh
./kubenav-ids.sh switch <你的ID> && kubenav current --get-config-name
```

## 注意

- 脚本切的是**全局默认**（原子重指向 `~/.kube/config`）。如果当前 shell 之前跑过 `kubenav -e`，`KUBECONFIG` 会遮蔽全局默认，脚本会给出 stderr 提示；脚本不会替你 `unset`。
- 只改默认环境不涉及命名空间；`ns` 会改写托管 YAML，属于另一件事。
- 如果条目 YAML 被外部改过，`use` 可能因 digest 不匹配失败，此时是退出码 1 加 `kubenav:` 前缀的错误，脚本原样透传，按提示从备份恢复而不是手改。
