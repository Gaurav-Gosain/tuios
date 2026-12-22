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
- the same size in rows and columns
- the same environment, without the variables that name a pane or a session
- the same colours and cell size for the answers to terminal queries

A pane that runs a command never gets a warm shell. A pane that does not match
starts its shell the usual way. The daemon keeps shells for the two requests
that it saw last. It starts a new shell after a pane takes one.

In a tiled layout, each new pane has a different size. The client tells the
daemon the size of the next pane on the workspace on screen. The daemon keeps
the warm shell at that size. When the layout, the workspace or the size of
the terminal changes, the daemon stops the warm shell and starts one at the
new size. It waits until the layout is still for 0.4 seconds, so a burst of
changes starts no shells. A pane that you open within that time starts its
shell the usual way.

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
only you can read. It sends `SIGUSR2` to zsh and fish, and a hook reads the
file at once. In bash, a `DEBUG` trap reads the file before the first command.
Then the hook deletes the file.

bash has one `DEBUG` trap. The hook goes in after the first `PROMPT_COMMAND`,
when your files and bash-preexec have set theirs. It runs your trap after
itself, and puts your trap back once it has read the file. If `PROMPT_COMMAND`
is read-only, the hook cannot go in. The warm shell then ends, and the pane
starts its shell the usual way.

The daemon gives a waiting shell `TUIOS_WARM_ENV`, the path of this file.
The hook removes the variable. A waiting zsh or bash with `[shell]
integration = "off"` also gets `TUIOS_NO_MARKS`. Then the shell loads the
hook without prompt marks. The shell removes this variable too.

A warm shell gets these variables only after its rc files run. So the daemon
reads the startup files of the shell before it starts a warm shell. If a file
names one of the variables above, the daemon keeps no warm shell of that kind
and writes the reason to its log once. New panes then start that shell the
usual way. The daemon reads the files again when they change.

The daemon reads these files:

- bash: `.bashrc`, `.bash_profile`, `.bash_login` and `.profile`
- zsh: `.zshenv`, `.zprofile`, `.zshrc` and `.zlogin`, in `ZDOTDIR` and in your home folder
- fish: `config.fish` and `conf.d/*.fish`

The daemon does not read a file that one of these files sources. If such a
file reads `TUIOS_PANE_ID` while the shell starts, set `warm_shells = 0`.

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
