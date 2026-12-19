# tuios warm shell hook for bash. See warm.zsh for what it does.

if [[ -n ${TUIOS_WARM_ENV-} ]]; then
    __tuios_warm=$TUIOS_WARM_ENV
    builtin unset TUIOS_WARM_ENV
    __tuios_warm_trap=$(builtin trap -p DEBUG)

    __tuios_warm_take() {
        [[ -n ${__tuios_warm-} && -r $__tuios_warm ]] || return 0
        builtin source -- "$__tuios_warm"
        command rm -f -- "$__tuios_warm"
        builtin unset __tuios_warm
        if [[ -n $__tuios_warm_trap ]]; then
            builtin eval "$__tuios_warm_trap"
        else
            builtin trap - DEBUG
        fi
        builtin unset __tuios_warm_trap
        return 0
    }

    # bash runs no trap but WINCH at the prompt, and a WINCH there redraws
    # the prompt on a new line. tuios sends no signal to bash: the DEBUG trap
    # reads the file before the first command runs. The user's DEBUG trap is
    # put back after that.
    builtin trap '__tuios_warm_take' DEBUG
    : >|"$__tuios_warm.ready"
fi
