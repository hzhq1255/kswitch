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
