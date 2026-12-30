# Time marks

Time marks show when each command ran and when each agent turn started and
finished. They show at the right edge of each pane, on the line where the
command or the turn started.

```
$ make test                                      14:32:05 · 2.3s · exit 0
ok  ./...
$ claude                                         14:33:10 · prompt
...
                                                 14:35:42 · done · 2m 32s
```

## Turn the time marks on and off

- Press <kbd>Prefix</kbd> <kbd>t</kbd> <kbd>m</kbd> (default: <kbd>Ctrl</kbd>+<kbd>B</kbd> <kbd>t</kbd> <kbd>m</kbd>, action `toggle_time_marks`).
  The command palette has the same action: "Time marks: show when commands
  and agent turns ran".
- To show them at every start, set
  [`appearance.time_marks`](config-options.md#appearance.time_marks) to `true`.

Point at a time to see the full date and how long ago it was, for example
`Wed 10 Dec 14:32:05 (3 min ago)`.

## What gets a time

- **A command.** The shell must mark its commands with OSC 133 (shell
  integration). The label shows the time the command started, how long it
  ran and its exit code. A command that still runs shows `running`. A prompt
  where you pressed enter alone gets no label.
- **An agent turn.** An agent with hooks (Claude Code, Codex and the others in
  [AGENT_STATE.md](AGENT_STATE.md)) reports when a turn starts and ends.
  The label `prompt` marks the start. The label `done` marks the end, with
  how long the turn took. The mark is on the line of the cursor when the hook
  arrives. An agent that redraws its input box can move the text away from
  that line.

A full-screen program, such as an editor, shows no time marks.

## Where the times come from

In daemon mode, the daemon records the time of each mark when output arrives. The times
stay across detach and reattach, and they show on every client. A
client asks the daemon for the times only while time marks are on. In standalone mode,
the client reads the marks directly from each pane's local terminal.

tuios keeps one time per mark, not one per line. A pane with 10,000 lines of
output and no marks costs nothing more.

## tuios time-marks

```sh
tuios time-marks                  # the times of the focused pane
tuios time-marks -w build --json  # the marks of the pane named build as JSON
```

See [CLI_REFERENCE.md](CLI_REFERENCE.md#tuios-time-marks).
