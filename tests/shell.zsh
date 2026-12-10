#!/usr/bin/env zsh
set -eu

binary=${1:A}
plugin=${0:A:h:h}/kubenav.plugin.zsh
sandbox=$(mktemp -d "${TMPDIR:-/tmp}/kubenav-shell.XXXXXXXX")
trap '
    [[ -z ${alpha_pid-} ]] || kill "$alpha_pid" 2>/dev/null || true
    [[ -z ${beta_pid-} ]] || kill "$beta_pid" 2>/dev/null || true
    rm -rf -- "$sandbox"
' EXIT
export HOME="$sandbox/home" KUBENAV_HOME="$sandbox/library with spaces"
export KSWITCH_HOME="$sandbox/unused legacy library"
export XDG_CONFIG_HOME="$sandbox/english"
export PATH="${binary:h}:$PATH"
unset KUBECONFIG _KSWITCH_ZSH_WRAPPER
mkdir -m 700 "$HOME" "$HOME/.kube"
mkdir -p -m 700 "$XDG_CONFIG_HOME/kswitch"
print -r -- '{"language":"en"}' > "$XDG_CONFIG_HOME/kswitch/config.json"
source "$plugin"
(( ! $+functions[kswitch] && ! $+aliases[kswitch] ))
zsh -fic '
    set -eu
    # 模拟先加载的旧插件，保留它的命令、补全和提示符钩子。
    function kswitch() { print -r -- legacy; }
    function _get_current_kswtich_cluster_function() { kswitch; }
    function _legacy_complete() { return 0; }
    function _sync_kube_context() { return 0; }
    autoload -Uz add-zsh-hook
    add-zsh-hook precmd _sync_kube_context
    autoload -Uz compinit
    # 保留补全审计，忽略不安全项，避免在无终端时请求确认。
    compinit -D -i
    compdef _legacy_complete kswitch
    source "$1"
    [[ ${_comps[kubenav]} == _kubenav_complete && ${_comps[kswitch]} == _legacy_complete ]]
    [[ $(kswitch) == legacy && $(_get_current_kswtich_cluster_function) == legacy ]]
    legacy_hook=${precmd_functions[(Ie)_sync_kube_context]}
    kubenav_hook=${precmd_functions[(Ie)_kubenav_prompt]}
    (( legacy_hook && legacy_hook < kubenav_hook ))
' completion "$plugin"

for name in global alpha beta; do
    cat > "$sandbox/$name.yaml" <<EOF
apiVersion: v1
kind: Config
current-context: context-$name
clusters:
- name: cluster
  cluster: {server: https://$name.example.invalid}
users:
- name: operator
  user: {token: test-only-$name}
contexts:
- name: context-$name
  context: {cluster: cluster, user: operator, namespace: ns-$name}
EOF
    print -r -- y | kubenav import --no-edit "$sandbox/$name.yaml"
done

# 验证插件从二进制取命令和选项，而非维护第二张静态表。
(
    typeset -a offered=()
    function compadd() { offered+=("$@"); }
    function _files() { offered+=("file-completion"); }
    words=(kubenav '')
    CURRENT=2
    _kubenav_complete
    (( ${offered[(Ie)restore]} && ${offered[(Ie)--env]} && ${offered[(Ie)alpha]} ))
    offered=()
    words=(kubenav import '')
    CURRENT=3
    _kubenav_complete
    (( ${offered[(Ie)--context]} && ${offered[(Ie)--description]} && ${offered[(Ie)file-completion]} ))
    offered=()
    words=(kubenav current --)
    _kubenav_complete
    (( ${offered[(Ie)--get-config-name]} && ${offered[(Ie)--get-context]} &&
       ${offered[(Ie)--get-user]} && ${offered[(Ie)--get-cluster]} &&
       ${offered[(Ie)--get-namespace]} ))
    offered=()
    words=(kubenav ns '')
    CURRENT=3
    _kubenav_complete
    (( ${#offered} == 0 ))
)

cp "$sandbox/global.yaml" "$HOME/.kube/config"
if kubenav global; then
    print -u2 -- "switch unexpectedly overwrote a regular file"
    exit 1
fi
[[ ! -L "$HOME/.kube/config" ]]
cmp -s "$sandbox/global.yaml" "$HOME/.kube/config"
mv "$HOME/.kube/config" "$HOME/.kube/config.original"

kubenav global
[[ -z ${KUBECONFIG-} && -L "$HOME/.kube/config" ]]
[[ $(kubenav current --get-config-name) == global ]]
[[ $(kubenav current --get-context) == context-global ]]
[[ $(kubenav current --get-user) == operator ]]
[[ $(kubenav current --get-cluster) == cluster ]]
[[ $(kubenav current --get-namespace) == ns-global ]]
initial=$(readlink "$HOME/.kube/config")

# 用文件 + 有界轮询代替阻塞 FIFO：任一子会话提前退出时，另一端在限定时间内
# 就会失败返回，而不是永久阻塞到 CI 超时（曾导致 macOS job 15 分钟被取消）。
for name in alpha beta; do
    zsh -fc '
        set -eu
        source "$1"
        if [[ $2 == alpha ]]; then
            export XDG_CONFIG_HOME="$3/chinese"
            kubenav -e "$2" > "$3/switch-$2" || { print error > "$3/ready-$2"; exit 1; }
        else
            kubenav use --env "$2" > "$3/switch-$2" || { print error > "$3/ready-$2"; exit 1; }
        fi
        target=$KUBECONFIG
        print ready > "$3/ready-$2"
        # 等待父进程发出继续信号；最多 20 秒，避免 CI 上无限阻塞。
        for i in {1..200}; do
            [[ -e "$3/go-$2" ]] && break
            sleep 0.1
        done
        [[ -e "$3/go-$2" ]] || { print -u2 -- "no go signal for $2"; exit 1; }
        [[ $KUBECONFIG == "$target" && -f "$target" ]]
        result=$(kubenav current)
        [[ $result == *"Context: context-$2"* || $result == *"上下文：context-$2"* ]]
        _kubenav_prompt
        [[ $KUBE_PS1_CLUSTER == "$2" && $KUBE_PS1_CONTEXT == "context-$2" && $KUBE_PS1_NAMESPACE == "ns-$2" ]]
        [[ $KUBE_PS1_CLUSTER_FUNCTION == _kubenav_cluster &&
           $($KUBE_PS1_CLUSTER_FUNCTION) == "$2" && $(_get_current_kswtich_cluster_function) == "$2" ]]
        if kubenav -e nonexistent; then exit 1; fi
        [[ $KUBECONFIG == "$target" ]]
    ' session "$plugin" "$name" "$sandbox" &
    if [[ $name == alpha ]]; then alpha_pid=$!; else beta_pid=$!; fi
done

# 有界收集 ready：任一子会话提前退出就立刻判定失败，不再永久阻塞。
read_status() {
    local file=$1 pid=$2 i
    for i in {1..100}; do
        [[ -s $file ]] && { print -r -- "$(<"$file")"; return 0; }
        kill -0 "$pid" 2>/dev/null || { print -r -- "exited"; return 0; }
        sleep 0.1
    done
    print -r -- "timeout"
}
alpha_status=$(read_status "$sandbox/ready-alpha" "$alpha_pid")
beta_status=$(read_status "$sandbox/ready-beta" "$beta_pid")
if [[ $alpha_status != ready || $beta_status != ready ]]; then
    print -u2 -- "a session-local switch failed (alpha=$alpha_status beta=$beta_status)"
fi
if [[ $alpha_status == ready && $beta_status == ready ]]; then
    grep -q '^已切换当前会话：' "$sandbox/switch-alpha"
    grep -q '^Switched (env): ' "$sandbox/switch-beta"
    [[ $(readlink "$HOME/.kube/config") == "$initial" && -z ${KUBECONFIG-} ]]
    kubenav use beta
    kubenav use global
    # 用 __complete 的 ID/名称协议取 ID；人读表格只用于展示，不作为解析入口。
    beta_id=$(kubenav __complete | paste - - | awk -F'\t' '$2 == "beta" {print $1; exit}')
    [[ -n $beta_id ]] || { print -u2 -- "cannot resolve beta ID from __complete"; exit 1; }
    print -r -- "$beta_id" | kubenav
    [[ $(kubenav current) == *"Context: context-beta"* ]]
    kubenav use global
fi
[[ $alpha_status != ready ]] || print go > "$sandbox/go-alpha"
[[ $beta_status != ready ]] || print go > "$sandbox/go-beta"
wait "$alpha_pid"
[[ $alpha_status == ready ]] || exit 1
wait "$beta_pid"
unset alpha_pid beta_pid
[[ -z ${KUBECONFIG-} && $(readlink "$HOME/.kube/config") == "$initial" ]]
[[ ! -e "$KSWITCH_HOME" ]]
configs=("$KUBENAV_HOME"/configs/*.yaml)
(( ${#configs} == 3 ))
print -r -- "PASS: completion, legacy plugin coexistence, regular-file guard, legacy selectors, two concurrent zsh -e shells, prompt, and stable file count"
