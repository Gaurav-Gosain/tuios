# Warm shells

The daemon starts shells before you ask for them. A new pane then opens on a
prompt that is already drawn.

```toml
[shell]
warm_shells = 1   # 0 turns warm shells off, at most 8
```

A far daemon keeps warm shells of its own. Panes that you open on a host over
TRP or SSH use the shells of that host.

## Which panes get a warm shell

A pane gets a warm shell only when its request matches the shell exactly:

- the same shell path and arguments
- the same folder
- the same environment, without the variables that name a pane or a session
- the same colours and cell size for the answers to terminal queries

A pane that runs a command never gets a warm shell. A pane that does not match
starts its shell the usual way. The daemon keeps shells for the two requests
that it saw last. It starts a new shell after a pane takes one.

The bash, zsh and fish shells can wait in the pool. Other shells always start
the usual way.

## What is ready before the take

Before the take, the shell has:

- its command, folder and environment
- its rc files, which have run
- its prompt, which it has drawn

A reader answers the terminal queries of the shell while it waits. Fish waits
for this answer before it draws its prompt.

## What the take sets

These variables name the pane. A waiting shell does not have them:

- `TUIOS_PANE_ID`, `TUIOS_WINDOW_ID`, `TUIOS_SESSION`
- `TUIOS_PANE_TOKEN` and `TUIOS_PANE_GRANTS`
- the `HERDR_*` variables

When a pane takes a shell, the daemon writes these variables to a file that
only you can read. Then it sets the size of the pane and sends `SIGWINCH`. A
hook in the shell reads the file before the next prompt or the first command.
Then the hook deletes the file.

The daemon gives a waiting shell `TUIOS_WARM_ENV`, the path of this file.
The hook removes the variable. A waiting zsh or bash with `[shell]
integration = "off"` also gets `TUIOS_NO_MARKS`. Then the shell loads the
hook without prompt marks. The shell removes this variable too.

An rc file that reads `TUIOS_PANE_ID` while the shell starts sees no value. If
your rc file needs it, set `warm_shells = 0`.

## Cost

Each warm shell uses memory. On one Linux machine, a waiting shell used this
much:

| Shell | RSS |
|---|---|
| bash | 8 MB |
| zsh | 9 MB |
| fish | 17 MB |

A waiting shell does not wake. Its reader waits in `poll` and uses no CPU.

Warm shells stop when the daemon stops. A live upgrade stops them before the
new daemon starts. The new daemon starts its own.
