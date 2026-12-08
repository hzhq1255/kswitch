#!/usr/bin/env zsh
set -eu

binary=${1:A}
plugin=${0:A:h:h}/kswitch.plugin.zsh
sandbox=$(mktemp -d "${TMPDIR:-/tmp}/kswitch-shell.XXXXXXXX")
trap '
    [[ -z ${alpha_pid-} ]] || kill "$alpha_pid" 2>/dev/null || true
    [[ -z ${beta_pid-} ]] || kill "$beta_pid" 2>/dev/null || true
    rm -rf -- "$sandbox"
' EXIT
export HOME="$sandbox/home" KSWITCH_HOME="$sandbox/library with spaces"
export XDG_CONFIG_HOME="$sandbox/english"
export PATH="${binary:h}:$PATH"
unset KUBECONFIG
mkdir -m 700 "$HOME" "$HOME/.kube"
mkdir -p -m 700 "$XDG_CONFIG_HOME/kswitch"
print -r -- '{"language":"en"}' > "$XDG_CONFIG_HOME/kswitch/config.json"
source "$plugin"
zsh -fc '
    autoload -Uz compinit
    # 保留补全审计，忽略不安全项，避免在无终端时请求确认。
    compinit -D -i
    source "$1"
    [[ ${_comps[kswitch]} == _kswitch_complete ]]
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
    print -r -- y | kswitch import --no-edit "$sandbox/$name.yaml"
done

# 验证插件从二进制取命令和选项，而非维护第二张静态表。
(
    typeset -a offered=()
    function compadd() { offered+=("$@"); }
    function _files() { offered+=("file-completion"); }
    words=(kswitch '')
    CURRENT=2
    _kswitch_complete
    (( ${offered[(Ie)restore]} && ${offered[(Ie)--env]} && ${offered[(Ie)alpha]} ))
    offered=()
    words=(kswitch import '')
    CURRENT=3
    _kswitch_complete
    (( ${offered[(Ie)--context]} && ${offered[(Ie)--description]} && ${offered[(Ie)file-completion]} ))
    offered=()
    words=(kswitch current --)
    _kswitch_complete
    (( ${offered[(Ie)--get-config-name]} && ${offered[(Ie)--get-context]} &&
       ${offered[(Ie)--get-user]} && ${offered[(Ie)--get-cluster]} ))
)

cp "$sandbox/global.yaml" "$HOME/.kube/config"
if kswitch global; then
    print -u2 -- "switch unexpectedly overwrote a regular file"
    exit 1
fi
[[ ! -L "$HOME/.kube/config" ]]
cmp -s "$sandbox/global.yaml" "$HOME/.kube/config"
mv "$HOME/.kube/config" "$HOME/.kube/config.original"

kswitch global
[[ -z ${KUBECONFIG-} && -L "$HOME/.kube/config" ]]
[[ $(kswitch current --get-config-name) == global ]]
[[ $(kswitch current --get-context) == context-global ]]
[[ $(kswitch current --get-user) == operator ]]
[[ $(kswitch current --get-cluster) == cluster ]]
initial=$(readlink "$HOME/.kube/config")

mkfifo "$sandbox/ready-alpha" "$sandbox/go-alpha" "$sandbox/ready-beta" "$sandbox/go-beta"
for name in alpha beta; do
    zsh -fc '
        set -eu
        source "$1"
        if [[ $2 == alpha ]]; then
            export XDG_CONFIG_HOME="$3/chinese"
            kswitch -e "$2" > "$3/switch-$2" || { print error > "$3/ready-$2"; exit 1; }
        else
            kswitch use --env "$2" > "$3/switch-$2" || { print error > "$3/ready-$2"; exit 1; }
        fi
        target=$KUBECONFIG
        print ready > "$3/ready-$2"
        read -r _ < "$3/go-$2"
        [[ $KUBECONFIG == "$target" && -f "$target" ]]
        result=$(kswitch current)
        [[ $result == *"Context: context-$2"* || $result == *"上下文：context-$2"* ]]
        _kswitch_prompt
        [[ $KUBE_PS1_CLUSTER == "$2" && $KUBE_PS1_CONTEXT == "context-$2" && $KUBE_PS1_NAMESPACE == "ns-$2" ]]
        if kswitch -e nonexistent; then exit 1; fi
        [[ $KUBECONFIG == "$target" ]]
    ' session "$plugin" "$name" "$sandbox" &
    if [[ $name == alpha ]]; then alpha_pid=$!; else beta_pid=$!; fi
done

read -r alpha_status < "$sandbox/ready-alpha"
read -r beta_status < "$sandbox/ready-beta"
if [[ $alpha_status == ready && $beta_status == ready ]]; then
    grep -q '^已切换当前会话：' "$sandbox/switch-alpha"
    grep -q '^Switched (env): ' "$sandbox/switch-beta"
    [[ $(readlink "$HOME/.kube/config") == "$initial" && -z ${KUBECONFIG-} ]]
    kswitch use beta
    kswitch use global
    beta_id=$(kswitch ls beta | awk 'NR == 2 {print $1}')
    print -r -- "$beta_id" | kswitch
    [[ $(kswitch current) == *"Context: context-beta"* ]]
    kswitch use global
else
    print -u2 -- "a session-local switch failed"
fi
[[ $alpha_status != ready ]] || print go > "$sandbox/go-alpha"
[[ $beta_status != ready ]] || print go > "$sandbox/go-beta"
wait "$alpha_pid"
wait "$beta_pid"
unset alpha_pid beta_pid
[[ -z ${KUBECONFIG-} && $(readlink "$HOME/.kube/config") == "$initial" ]]
configs=("$KSWITCH_HOME"/configs/*.yaml)
(( ${#configs} == 3 ))
print -r -- "PASS: completion, regular-file guard, legacy selectors, two concurrent zsh -e shells, prompt, and stable file count"
