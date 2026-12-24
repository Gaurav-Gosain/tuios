# tuios warm shell hook for bash. See warm.zsh for what it does.
#
# bash runs no trap but WINCH at the prompt, and a WINCH there redraws the
# prompt on a new line. tuios sends no signal to bash: a DEBUG trap reads the
# file before the first command runs.
#
# The trap goes in at the end of the first PROMPT_COMMAND and not here. By then
# the user's files, and bash-preexec, which installs itself at the first
# prompt, have set their own DEBUG trap. The hook runs that trap after itself,
# and puts it back as it was once the file is read. The shell is ready only
# when the hook is in.

if [[ -n ${TUIOS_WARM_ENV-} ]]; then
    __tuios_warm=$TUIOS_WARM_ENV
    builtin unset TUIOS_WARM_ENV

    # A read-only PROMPT_COMMAND keeps the hook out. The shell ends, and the
    # pane starts one the usual way.
    (PROMPT_COMMAND=) 2>/dev/null || builtin exit 0

    # bash puts the DEBUG trap back when a function or a sourced file returns,
    # so these two texts change it outside of both.
    __tuios_warm_hook='if [[ -r ${__tuios_warm-} ]]; then __tuios_warm_take; if [[ -n $__tuios_warm_trap ]]; then builtin trap -- "$__tuios_warm_trap" DEBUG; else builtin trap - DEBUG; fi; builtin unset __tuios_warm_trap; fi; '
    __tuios_warm_arm='builtin eval "__tuios_warm_user $(builtin trap -p DEBUG)"; builtin trap -- "$__tuios_warm_hook$__tuios_warm_trap" DEBUG; __tuios_warm_armed'
    __tuios_warm_line='builtin eval "${__tuios_warm_arm-}"'

    __tuios_warm_take() {
        builtin source -- "$__tuios_warm"
        command rm -f -- "$__tuios_warm"
        builtin unset __tuios_warm
        return 0
    }

    # The arguments are what trap -p prints: trap -- 'the command' DEBUG
    __tuios_warm_user() {
        __tuios_warm_trap=${3-}
    }

    __tuios_warm_armed() {
        builtin local i
        if ((BASH_VERSINFO[0] > 5 || (BASH_VERSINFO[0] == 5 && BASH_VERSINFO[1] >= 1))); then
            for i in "${!PROMPT_COMMAND[@]}"; do
                if [[ ${PROMPT_COMMAND[i]} == "$__tuios_warm_line" ]]; then
                    builtin unset "PROMPT_COMMAND[$i]"
                fi
            done
        else
            PROMPT_COMMAND=${PROMPT_COMMAND/$'\n'"$__tuios_warm_line"/}
        fi
        builtin unset __tuios_warm_line __tuios_warm_arm __tuios_warm_hook
        : >|"$__tuios_warm.ready"
        # bash-preexec runs preexec for the first command it sees after this
        # call. That command is the user's, not one of the lines above.
        if builtin declare -F __bp_interactive_mode >/dev/null; then
            __bp_interactive_mode
        fi
        return 0
    }

    if ((BASH_VERSINFO[0] > 5 || (BASH_VERSINFO[0] == 5 && BASH_VERSINFO[1] >= 1))); then
        PROMPT_COMMAND+=("$__tuios_warm_line")
    else
        PROMPT_COMMAND=${PROMPT_COMMAND-}$'\n'$__tuios_warm_line
    fi
fi
