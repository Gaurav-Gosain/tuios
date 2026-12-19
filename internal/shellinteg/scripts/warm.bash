# tuios warm shell hook for bash. See warm.zsh for what it does.

if [[ -n ${TUIOS_WARM_ENV-} ]]; then
    __tuios_warm=$TUIOS_WARM_ENV
    builtin unset TUIOS_WARM_ENV
    __tuios_warm_trap=$(builtin trap -p WINCH)

    __tuios_warm_take() {
        [[ -n ${__tuios_warm-} && -r $__tuios_warm ]] || return 0
        builtin source -- "$__tuios_warm"
        command rm -f -- "$__tuios_warm"
        builtin unset __tuios_warm
        if [[ -n $__tuios_warm_trap ]]; then
            builtin eval "$__tuios_warm_trap"
        else
            builtin trap - WINCH
        fi
        builtin unset __tuios_warm_trap
        return 0
    }

    # bash runs the WINCH trap at the prompt, and no other trap: readline
    # handles SIGWINCH itself. The user's WINCH trap is put back after the
    # take, so it never sees this signal. PS0 and PROMPT_COMMAND cannot
    # export a variable to the command that runs next, so the trap is the
    # path that counts. The DEBUG trap is left to the user's setup.
    builtin trap '__tuios_warm_take' WINCH
    : >|"$__tuios_warm.ready"
fi
