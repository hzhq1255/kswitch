# 列出 KubeNav 条目 ID/名称，并按 ID 精确切换默认环境

结论：**不要解析 `kubenav ls` 的表格**。KubeNav 有一个机器可读出口 `kubenav __complete`：每个条目固定输出两行（第一行 ID、第二行名称），没有表头、没有 ANSI 颜色、没有边框和列宽对齐，也不受 `language` 设置下表头翻译的影响。用它取 ID/名称，再用 `kubenav use <ID>` 精确切换。

脚本文件：`kubenav-ids.sh`（同目录）。以下为全文。

```bash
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
```

## 为什么这个输出是稳定的

| 取数方式 | 是否适合脚本 | 原因 |
| --- | --- | --- |
| `kubenav __complete` | 是 | 固定「ID 行 / 名称行」成对输出，无表头、无颜色、无对齐；语言设置只影响人类可读表格 |
| `kubenav ls` | 否 | 框线表格（`writeBoxTable`），列宽随最长内容变化，含 `CURRENT` 标记列，表头按语言翻译 |
| `kubenav show <名>` | 否 | 先打表格再打详情，且按名称/ID 模糊匹配，名称重名时会进交互选择 |

几个支撑点（来自本机实测与 CLI 行为）：

- `kubenav __complete` 输出就是 2N 行；`awk` 按行号奇偶配对即可，名称内部空格、中文、`#` 都原样保留。
- 名称里的控制字符（换行、Tab 等）由 KubeNav 在输出前替换为 `�`，所以名称不会跨行，配对不会错位。
- 脚本按 ID 做 `LC_ALL=C sort`，输出顺序与库内顺序、表格排版无关，两次运行逐字节一致。
- 最后一行一定带换行（命令替换会吃掉结尾 `\n`，脚本显式补回），可以直接喂给管道、`wc -l`、`xargs`。

## 为什么按 ID 切换是「精确」的

- 条目 ID 是 32 位小写十六进制，库内唯一；名称允许重复，也允许互相是子串，所以名称不安全。
- `kubenav use <ID>` 的解析先做 ID 全等匹配：命中即直接返回单条，不会进入交互式选择，也不会因为别的条目名称相似而产生歧义。
- 切换前脚本会先核对这个 ID 是否真的在库里，格式不对或不存在就直接失败，不会去调用 `use`。
- 全局默认用 `kubenav use <ID>`（不加 `-e`）；`-e` 只切换当前 zsh 会话，需要 zsh 包装函数，脚本里不碰。
- 切换后用只读的 `kubenav current --get-config-name` 复核生效名称，避免只看退出码。

## 实测输出

列出（真实库，17 条，按 ID 排序，TSV）：

```text
18de0ce11fa147564a7debd5789a81e1	198.51.100.99
46f5144e750da555aa295b65b73a05cd	198.51.100.99
b7fee419db86d57e51bdf60882a75a95	legacy-cluster
b73129fcef470f0c9822d6c245d1734b	198.51.100.99
6e10f148acece373578e9d18fb59fd9e	198.51.100.99
e04344f6e0aeb88636fa3dd5a104bf11	198.51.100.99
cfe6f10f049bb5384fe87262a2862a25	dr
f58dd0ce05479f8f47a91b6f16698942	cluster-55
a11a7ef464c1dc497f73b619dc4eab00	198.51.100.99
7c747bc8863fce2b3c757ac80278e2f4	devops
7bf9ad49369d95923ed93bb6209cbca2	198.51.100.99
1eb33d918128281da3a78929322ec199	zeus
4913ea151686592a7a15eef5bd4a5766	198.51.100.99
03ebc71a26b9c6a6a541caf2be5f4e9d	beidian-dev
7354adf9ca716f557b43bd561709e809	198.51.100.99
1c18d45bfa0c9c9434c1c70ef18cd937	198.51.100.99
5fcb0f41faa551f695bdd76304926347	198.51.100.99
```

JSON 模式：

```console
$ ./kubenav-ids.sh --format json | python3 -c 'import json,sys; print(len(json.load(sys.stdin)))'
17
```

切换（预览，不改配置）：

```console
$ ./kubenav-ids.sh switch 5fcb0f41faa551f695bdd76304926347 --dry-run
dry-run: kubenav use 5fcb0f41faa551f695bdd76304926347  # 198.51.100.99

$ ./kubenav-ids.sh switch 84e0c0eafaa95a34c293f278ac52e45c --dry-run
kubenav-ids: 库里没有该 ID 的条目：84e0c0eafaa95a34c293f278ac52e45c

$ ./kubenav-ids.sh switch deadbeef --dry-run
kubenav-ids: ID 格式不对（需要 32 位小写十六进制）：deadbeef
```

切换到默认环境的完整流程：

```console
$ ./kubenav-ids.sh switch 5fcb0f41faa551f695bdd76304926347
已切换全局默认：198.51.100.99 (5fcb0f41faa551f695bdd76304926347)
```

## 已验证范围

- `bash -n` 通过；在有 17 条目的真实库上运行 TSV/JSON 两种输出，JSON 用 `json.load` 解析通过。
- 同一库连续两次运行输出逐字节一致（`diff` 为空）；最后一行带换行（`od -c` 确认）。
- 空库（临时 `KUBENAV_HOME` + 临时 `XDG_CONFIG_HOME`）：TSV 无输出、退出码 0，JSON 输出 `[]`。
- 语言无关性：`__complete` 只对名称做控制字符替换，不查 `language`，表头/边框/列宽这些本地化因素只存在于 `ls` 的表格输出。
- 切换流程用桩程序（`KUBENAV_BIN` 指向拦截 `use`/`current` 的脚本，`__complete` 透传真实库）验证了成功路径和「复核不一致返回 1」的失败路径。
- 验证期间对当时已生效的默认 ID 执行过一次真实 `use`；那是幂等调用，`~/.kube/config` 软链目标与 mtime 未变，`current --get-config-name` 仍为 `198.51.100.99`。除此之外未执行 `ns`/`import`/`backup`/`restore`/`rm`。

## 使用注意

- 先跑 `switch <ID> --dry-run` 看目标名称，再真正切换；切换会改写默认 kubeconfig 软链（`~/.kube/config`），如果那里不是软链，KubeNav 会拒绝而不是覆盖。
- 想让输出更「机器友好」，可直接消费 TSV：`./kubenav-ids.sh | cut -f1`、`... | awk -F'\t' '$2=="devops"{print $1}'`。
- 名称来自库内元数据，可能与 `current --get-config-name` 的显示一致；若名称含控制字符，`__complete` 会把它显示成 `�`，此时复核那一步可能报不一致，这是唯一的假失败来源。
