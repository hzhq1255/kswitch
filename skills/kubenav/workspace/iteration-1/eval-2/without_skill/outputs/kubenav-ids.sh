#!/usr/bin/env bash
# kubenav-ids.sh —— 稳定输出 KubeNav 条目 ID/名称，并可按 ID 精确切换全局默认环境。
#
# 用法：
#   ./kubenav-ids.sh                      列出全部条目（TSV：ID<TAB>名称，按 ID 排序）
#   ./kubenav-ids.sh --format json        以 JSON 数组输出
#   ./kubenav-ids.sh switch <32位ID>      按 ID 精确切换全局默认环境
#   ./kubenav-ids.sh switch <32位ID> --dry-run   只打印将要执行的命令，不改动配置
#
# 为什么用 `kubenav __complete`：
#   - 它是机器可读协议：每个条目固定输出两行，第一行 ID、第二行名称，没有表头、没有 ANSI 颜色、
#     没有 `ls` 的宽表格/边框/对齐，也不受语言设置下表格标题翻译的影响。
#   - 名称中的控制字符（换行、Tab 等）已被 KubeNav 替换为 U+FFFD，所以不会破坏行结构。
#   - `kubenav ls` 的表格列宽随内容变化，解析必然脆弱，本脚本不使用。

set -euo pipefail

KUBENAV_BIN=${KUBENAV_BIN:-kubenav}
ID_RE='^[0-9a-f]{32}$'

die() { printf 'kubenav-ids: %s\n' "$*" >&2; exit 1; }

# 输出 "<ID>\t<名称>"，不排序。
read_entries() {
	local raw
	if ! raw=$("$KUBENAV_BIN" __complete); then
		die "kubenav __complete 执行失败（检查 KUBENAV_BIN 与配置库）"
	fi
	[ -z "$raw" ] && return 0
	# 偶数行是名称，用 $0 整行保留内部空格。
	printf '%s\n' "$raw" | awk 'NR % 2 == 1 { id = $0; next } { printf "%s\t%s\n", id, $0 }'
}

list_entries() {
	local fmt=$1
	local tsv
	tsv=$(read_entries | LC_ALL=C sort -t "$(printf '\t')" -k1,1)

	if [ "$fmt" = json ]; then
		if [ -z "$tsv" ]; then
			printf '[]\n'
			return 0
		fi
		printf '%s\n' "$tsv" | awk -F'\t' '
			function esc(s,   out, i, c) {
				out = ""
				for (i = 1; i <= length(s); i++) {
					c = substr(s, i, 1)
					if (c == "\\") out = out "\\\\"
					else if (c == "\"") out = out "\\\""
					else out = out c
				}
				return out
			}
			BEGIN { printf "[\n"; first = 1 }
			NF == 0 { next }
			{
				if (!first) printf ",\n"
				first = 0
				printf "  {\"id\": \"%s\", \"name\": \"%s\"}", $1, esc($2)
			}
			END { printf "\n]\n" }
		'
		return 0
	fi

	# 命令替换会吃掉末尾换行，这里补回，保证每行（含最后一行）都以 \n 结束。
	if [ -n "$tsv" ]; then printf '%s\n' "$tsv"; fi
}

switch_default() {
	local id=$1 dry_run=$2 line name

	[[ $id =~ $ID_RE ]] || die "ID 格式不对（需要 32 位小写十六进制）：$id"

	# 以库内的当前条目为准，避免拼错 ID 后仍去调用 use。
	line=$(read_entries | awk -F'\t' -v id="$id" '$1 == id { print; exit }')
	[ -n "$line" ] || die "库里没有该 ID 的条目：$id"
	name=${line#*$'\t'}

	if [ "$dry_run" = 1 ]; then
		printf 'dry-run: %q use %q  # %s\n' "$KUBENAV_BIN" "$id" "$name"
		return 0
	fi

	# ID 精确命中时 Candidates 直接返回单条，不会进入交互选择。
	"$KUBENAV_BIN" use "$id" || die "切换失败：$id"

	# 用只读的 current 复核，别只看 use 的退出码。
	local actual
	actual=$("$KUBENAV_BIN" current --get-config-name) || die "复核失败：kubenav current --get-config-name"
	if [ "$actual" != "$name" ]; then
		# 名称含控制字符时 __complete 会把它们显示成 U+FFFD，这里是唯一可能的假失败来源。
		printf 'kubenav-ids: 警告：期望 %s，实际生效 %s\n' "$name" "$actual" >&2
		exit 1
	fi
	printf '已切换全局默认：%s (%s)\n' "$name" "$id"
}

main() {
	local format=tsv dry_run=0
	# help 必须先于 -*) 分支匹配。
	case "${1:-}" in
	-h | --help | help)
		sed -n '2,14p' "$0" | sed 's/^# \{0,1\}//'
		return 0
		;;
	esac
	case "${1:-}" in
	"" | list | -*)
		if [ "${1:-}" = list ]; then shift; fi
		while [ $# -gt 0 ]; do
			case $1 in
			--format) format=${2:-}; shift 2 ;;
			--format=*) format=${1#*=}; shift ;;
			*) die "未知参数：$1" ;;
			esac
		done
		case $format in
		tsv | json) ;;
		*) die "--format 只支持 tsv 或 json" ;;
		esac
		list_entries "$format"
		;;
	switch)
		shift
		local id=${1:-}
		[ -n "$id" ] || die "用法：$0 switch <32位ID> [--dry-run]"
		shift
		while [ $# -gt 0 ]; do
			case $1 in
			--dry-run) dry_run=1; shift ;;
			*) die "未知参数：$1" ;;
			esac
		done
		switch_default "$id" "$dry_run"
		;;
	*) die "未知子命令：$1" ;;
	esac
}

main "$@"
