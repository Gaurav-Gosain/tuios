# Logging a pane to a file

**A pane log holds everything the pane prints while it runs.** A token a
command echoed, a secret a script printed and a file you showed with `cat` are
all in the file. Nothing is logged unless you ask for it, and the files are
readable by you only (mode 0600). The keys you type are not logged, but a
terminal that echoes them prints them, and that output is in the log. Read the
file before you share it.

A pane log is the raw bytes the program in the pane wrote to its terminal:
colour codes, cursor moves, the carriage returns the terminal adds. `cat` or
`less -R` shows it with its colours. To replay a pane with its timing, use
[record-pane](PANE_RECORDING.md) instead.

## Turn a log on and off

- Press <kbd>leader</kbd> <kbd>t</kbd> <kbd>o</kbd> (action `toggle_pane_log`)
  in the pane. The first press starts a log of the focused pane in the pane log
  folder. The next press stops it. The command palette has the same action:
  "Pane log: write this pane to a file, or stop the log".
- While a pane logs, its title shows `[log]`, on every client attached to the
  session, and `tuios list-windows --json` gives the pane `"logging": true`.
  The badge goes when the log ends.

The daemon writes the file, so a log runs with no client attached, in a
detached session, and after you close the terminal you started it from.

## tuios pipe-pane

```sh
tuios pipe-pane -f build.log             # log the focused pane to build.log
tuios pipe-pane -w build --log           # a new file in the pane log folder
tuios pipe-pane -w build                 # stop the pipe of the pane named build
tuios pipe-pane --list                   # the pipes that run
```

A relative `-f` is taken from the folder you run the command in. An existing
file is appended to. `--max-size` and `--keep` set the cap of this log.

`pipe-pane COMMAND` gives the output to a shell command instead of a file, as
tmux `pipe-pane` does. The daemon runs the command in the pane's folder, in a
process group of its own, and ends the group when the pipe stops.

```sh
tuios pipe-pane -w build 'grep --line-buffered ERROR >> ~/errors.txt'
tuios pipe-pane -I 'echo make test'      # types "make test" into the pane
```

`-O` (the default) gives the command the pane's output on its standard input.
`-I` types what the command prints into the pane. A pane has one pipe: a new
one replaces it. With `-o`, a pane that has a pipe gets it stopped and no new
one. The tmux shim's `pipe-pane` is this command (see
[TMUX_SHIM.md](TMUX_SHIM.md)), so `bind P pipe-pane -o 'cat >> ~/pane.log'`
style scripts work.

## Size cap and rotation

A log file holds at most `daemon.pane_log_max_mb` MiB (default 16). When it is
full, it moves to `NAME.1`, the older files move up by one (`NAME.1` to
`NAME.2`), and the file past `daemon.pane_log_keep` (default 3) is deleted.
The log goes on in a new, empty `NAME`. Read `NAME.3 NAME.2 NAME.1 NAME` in that
order to get the output in order:

```sh
cat build.log.3 build.log.2 build.log.1 build.log > build-all.log
```

A full file is the cap exactly: tuios cuts the output at the byte, not at a
line.

## Settings

The settings page (<kbd>leader</kbd> <kbd>,</kbd>, Daemon) has the three
options. `tuios config apply` or a save on the page puts them in force for the
next log.

| Option | Default | What it does |
| --- | --- | --- |
| `daemon.pane_log_dir` | the `pane-logs` folder beside the daemon log | The folder for logs that the key and `pipe-pane --log` start. An absolute path, or one that starts with `~`. |
| `daemon.pane_log_max_mb` | 16 | The most MiB one log file holds, up to 1024. |
| `daemon.pane_log_keep` | 3 | How many full files a log keeps, up to 20. |

A file in the folder is named after the session, the pane and the time it
started, such as `work-build-20261207-142301.log`.

## When a pipe ends

| What happens | The pipe |
| --- | --- |
| The key again, `tuios pipe-pane` with no target, or `stop-pipe-pane` | ends after the output it has. The command returns when the file is closed or the command has ended. |
| A new pipe on the same pane | replaces it. |
| The pane's program exits, or the pane is closed | ends after the last output. |
| The command exits | ends. |
| The daemon stops, or a live upgrade | ends. Start a new log after the upgrade. |
| The disk is full | ends. |

A daemon runs at most 32 pipes. A pipe never slows the pane: when the pane
prints faster than the file or the command takes it, the pipe catches up from
the daemon's buffer, and if that has moved on, the daemon log says how many
bytes were lost.

## Who may log

- Your own commands, on this machine, may write anywhere you may.
- A linked machine needs `files` in its `[hosts]` policy, and its file goes
  only where a linked file copy may go. See `files` in
  [CONFIGURATION.md](CONFIGURATION.md).
- A restricted connection, such as a pane that runs under strict grants,
  needs the admin grant to start or stop a pipe, because a pipe reads what
  the pane prints and a command pipe runs a program.

## Verbs

`pipe-pane`, `stop-pipe-pane` and `list-pipe-panes`. `tuios list-verbs pipe-pane`
gives the parameters and the result of each.
