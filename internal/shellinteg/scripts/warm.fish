# tuios warm shell hook for fish. See warm.zsh for what it does. tuios
# starts a warm fish with -C, which runs this after config.fish.

if set -q TUIOS_WARM_ENV
    set -g __tuios_warm $TUIOS_WARM_ENV
    set -e TUIOS_WARM_ENV

    function __tuios_warm_take --on-signal USR2 --on-event fish_prompt --on-event fish_preexec
        test -n "$__tuios_warm"; and test -r "$__tuios_warm"; or return 0
        source $__tuios_warm
        command rm -f -- $__tuios_warm
        set -e __tuios_warm
        functions -e __tuios_warm_take
    end
    echo -n >"$__tuios_warm.ready"
end
