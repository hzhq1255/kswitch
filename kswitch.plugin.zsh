# The binary handles all operations. Only this function changes the caller's environment.
function kswitch() {
    local target
    if [[ ${1-} == -e || ${1-} == --env || ( ${1-} == use && ( ${2-} == -e || ${2-} == --env ) ) ]]; then
        target=$(command kswitch "$@") || return $?
        [[ -n $target ]] || return 1
        export KUBECONFIG="$target"
        print -r -- "Switched (env): $target"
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
    commands=(use current ls show edit import probe rm backup restore tui help -e --env)
    case "${words[2]}" in
        import)
            if (( CURRENT > 2 )); then
                compadd -- --legacy --all-contexts --context --name --group --tags --description --no-edit --refresh --ssh --remote-path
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
        tui)
            if (( CURRENT > 2 )); then
                if [[ "${words[CURRENT-1]}" == --lang ]]; then
                    compadd -- zh-CN en auto
                else
                    compadd -- --lang
                fi
                return
            fi
            ;;
        current|help)
            (( CURRENT > 2 )) && return
            ;;
    esac
    (( CURRENT == 2 )) && compadd -- "${commands[@]}"
    if [[ "${words[2]}" == use ]]; then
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
