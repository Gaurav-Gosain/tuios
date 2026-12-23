# tuios shell integration for fish.
#
# fish 4 marks its prompts and commands with OSC 133 by itself. This file adds
# a C mark and a D mark with a random key of this shell. Text that a command
# prints cannot hold the key, so tuios run does not take a mark in that text
# for the end of the command.
#
# Turn it off with [shell] integration = "off" in the tuios config.

if status is-interactive; and string match -qr '^([4-9]|[1-9][0-9])\.' -- $version; and test -r /dev/urandom
    set -g __tuios_key ''
    # read stops at a zero byte, so one read can be short.
    for __tuios_i in (seq 64)
        read -z -n 128 -l __tuios_k </dev/urandom
        set __tuios_key $__tuios_key(string replace -ra '[^a-zA-Z0-9]' '' -- "$__tuios_k")
        test (string length -- "$__tuios_key") -ge 32; and break
    end
    set __tuios_key (string sub -l 32 -- "$__tuios_key")
    set -e __tuios_i
    if test (string length -- "$__tuios_key") -ge 16
        function __tuios_preexec --on-event fish_preexec
            printf '\e]133;C;tuios=%s\a' $__tuios_key
        end
        function __tuios_postexec --on-event fish_postexec
            printf '\e]133;D;%s;tuios=%s\a' $status $__tuios_key
        end
        printf '\e]133;D;0;tuios=%s\a' $__tuios_key
    end
end
