# tuios warm shell hook for zsh.
#
# tuios keeps a few shells started ahead of time, so a new pane opens on a
# prompt that is already drawn. Such a shell starts with no pane identity:
# TUIOS_WARM_ENV names a file that does not exist yet. When a pane takes the
# shell, tuios writes the pane's variables to that file and sends SIGWINCH.
# This hook reads the file once, on that signal, before the next prompt or
# before the first command, whichever comes first, and then takes its prompt
# hooks out.

[[ -n ${TUIOS_WARM_ENV-} ]] || 'builtin' 'return' 0
'builtin' 'typeset' -g _tuios_warm=$TUIOS_WARM_ENV
'builtin' 'unset' TUIOS_WARM_ENV

_tuios_warm_take() {
    [[ -n ${_tuios_warm-} && -r $_tuios_warm ]] || 'builtin' 'return' 0
    'builtin' 'source' -- "$_tuios_warm"
    if 'builtin' 'zmodload' -F zsh/files b:zf_rm 2>/dev/null; then
        zf_rm -f -- "$_tuios_warm"
    fi
    'builtin' 'unset' _tuios_warm
    precmd_functions=(${precmd_functions:#_tuios_warm_take})
    preexec_functions=(${preexec_functions:#_tuios_warm_take})
    'builtin' 'return' 0
}

precmd_functions=(_tuios_warm_take $precmd_functions)
preexec_functions=(_tuios_warm_take $preexec_functions)
# zsh runs TRAPWINCH at the prompt, so the variables are in place before
# anything is typed. A TRAPWINCH of the user's own wins, and the hooks above
# still read the file in time.
if (( ! ${+functions[TRAPWINCH]} )); then
    TRAPWINCH() { _tuios_warm_take }
fi
