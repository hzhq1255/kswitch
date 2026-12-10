# 业务操作由二进制完成，只有此函数能修改调用方的 shell 环境。
function kubenav() {
    local target message
    if [[ ${1-} == -e || ${1-} == --env || ( ${1-} == use && ( ${2-} == -e || ${2-} == --env ) ) ]]; then
        target=$(_KSWITCH_ZSH_WRAPPER=1 command kubenav "$@") || return $?
        if [[ $target == "KSWITCH-ENV "*$'\n'* ]]; then
            message=${target%%$'\n'*}
            message=${message#KSWITCH-ENV }
            target=${target#*$'\n'}
        else
            message="Switched (env): $target"
        fi
        [[ -n $target ]] || return 1
        export KUBECONFIG="$target"
        print -r -- "$message"
        return 0
    fi
    command kubenav "$@"
}

function _kubenav_prompt() {
    local result
    local -a fields
    if ! result=$(command kubenav current --prompt 2>/dev/null); then
        unset KUBE_PS1_CLUSTER KUBE_PS1_CONTEXT KUBE_PS1_NAMESPACE
        return 0
    fi
    fields=("${(@f)result}")
    export KUBE_PS1_CLUSTER_FUNCTION="_kubenav_cluster"
    export KUBE_PS1_CLUSTER="${fields[1]}"
    export KUBE_PS1_CONTEXT="${fields[2]}"
    export KUBE_PS1_NAMESPACE="${fields[3]}"
}

function _kubenav_cluster() {
    local result
    local -a fields
    result=$(command kubenav current --prompt 2>/dev/null) || return 0
    fields=("${(@f)result}")
    print -r -- "${fields[1]}"
}

# 兼容已有 kube-ps1 配置，保留旧插件自行定义的同名函数。
if (( ! $+functions[_get_current_kswtich_cluster_function] )); then
    function _get_current_kswtich_cluster_function() {
        _kubenav_cluster "$@"
    }
fi

function _kubenav_complete() {
    local -a commands candidates options
    # 去掉空输出产生的空元素，避免 compadd 空候选。
    if (( CURRENT == 2 )); then
        commands=("${(@f)$(command kubenav __command_metadata commands 2>/dev/null)}")
        commands=("${(@)commands:#}")
        options=("${(@f)$(command kubenav __command_metadata flags use 2>/dev/null)}")
        options=("${(@)options:#}")
        compadd -- "${commands[@]}" "${options[@]}"
    else
        options=("${(@f)$(command kubenav __command_metadata flags "${words[2]}" 2>/dev/null)}")
        options=("${(@)options:#}")
        (( $#options )) && compadd -- "${options[@]}"
    fi
    case "${words[2]}" in
        import)
            if (( CURRENT > 2 )); then
                _files
                return
            fi
            ;;
        backup|restore)
            if (( CURRENT > 2 )); then
                _files
                return
            fi
            ;;
        current|ns|tui|help)
            (( CURRENT > 2 )) && return
            ;;
    esac
    candidates=("${(@f)$(command kubenav __complete 2>/dev/null)}")
    candidates=("${(@)candidates:#}")
    (( $#candidates )) && compadd -- "${candidates[@]}"
}

autoload -Uz add-zsh-hook
if [[ -o interactive ]]; then
    add-zsh-hook precmd _kubenav_prompt
fi
if (( $+functions[compdef] )); then
    compdef _kubenav_complete kubenav
fi
