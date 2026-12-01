# The binary handles all operations. Only this function changes the caller's environment.
function kswitch() {
    local target message wrapper=1
    local -a action=("$@")
    if [[ ${action[1]-} == --lang && ${#action} -ge 2 ]]; then
        action=("${action[@]:2}")
    elif [[ ${action[1]-} == --lang=* ]]; then
        action=("${action[@]:1}")
    fi
    if [[ ${action[1]-} == -e || ${action[1]-} == --env || ( ${action[1]-} == use && ( ${action[2]-} == -e || ${action[2]-} == --env ) ) ]]; then
        [[ -t 1 ]] && wrapper=tty
        target=$(_KSWITCH_ZSH_WRAPPER=$wrapper command kswitch "$@") || return $?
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
    command kswitch "$@"
}

function _kswitch_prompt() {
    local result
    local -a fields
    if ! result=$(command kswitch current --prompt 2>/dev/null); then
        unset KUBE_PS1_CLUSTER KUBE_PS1_CONTEXT KUBE_PS1_NAMESPACE
        return 0
    fi
    fields=("${(@f)result}")
    export KUBE_PS1_CLUSTER_FUNCTION="_get_current_kswtich_cluster_function"
    export KUBE_PS1_CLUSTER="${fields[1]}"
    export KUBE_PS1_CONTEXT="${fields[2]}"
    export KUBE_PS1_NAMESPACE="${fields[3]}"
}

# Keep the name that existing kube-ps1 configurations may reference.
function _get_current_kswtich_cluster_function() {
    local result
    local -a fields
    result=$(command kswitch current --prompt 2>/dev/null) || return 0
    fields=("${(@f)result}")
    print -r -- "${fields[1]}"
}

function _kswitch_complete() {
    local -a commands candidates
    local command_index=2
    commands=(use current ls show edit import probe rm backup restore tui help -e --env --lang)
    if [[ "${words[CURRENT-1]}" == --lang ]]; then
        compadd -- zh-CN en auto
        return
    fi
    case "${words[2]}" in
        --lang) command_index=4 ;;
        --lang=*) command_index=3 ;;
    esac
    case "${words[command_index]}" in
        import)
            if (( CURRENT > command_index )); then
                compadd -- --legacy --all-contexts --context --name --group --tags --description --no-edit --refresh --ssh --remote-path
                _files
                return
            fi
            ;;
        backup|restore)
            if (( CURRENT > command_index )); then
                _files
                return
            fi
            ;;
        tui)
            if (( CURRENT > command_index )); then
                compadd -- --lang
                return
            fi
            ;;
        current|help)
            (( CURRENT > command_index )) && return
            ;;
    esac
    (( CURRENT == command_index )) && compadd -- "${commands[@]}"
    if [[ "${words[command_index]}" == use ]]; then
        compadd -- -e --env
    fi
    candidates=("${(@f)$(command kswitch __complete 2>/dev/null)}")
    compadd -- "${candidates[@]}"
}

autoload -Uz add-zsh-hook
if [[ -o interactive ]]; then
    add-zsh-hook -d precmd _sync_kube_context
    add-zsh-hook precmd _kswitch_prompt
fi
if (( $+functions[compdef] )); then
    compdef _kswitch_complete kswitch
fi
