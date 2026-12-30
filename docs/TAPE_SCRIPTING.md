# Tape Scripting

The tape DSL reference lives on the docs site: https://tuios.dev/docs/tape-scripting

It documents every keyword the parser accepts, timing, `tuios tape play`, `validate`, and `exec`. Recording happens in-app on `Ctrl+B T r`; see also [PROJECT_TAPES.md](PROJECT_TAPES.md) for `.tuios.tape` autorun and its trust boundary.

In short:

- `Action <name>` runs a global or prefix keybinding action from `tuios keybinds list`, such as `Action toggle_spotlight`. For a key that works only in a specific view, open that view and use `Press`.
- `Press "ctrl+b ?"` sends keys through tuios key handling, including the leader, prefixes, copy mode, and dialogs.
- `WaitFor <condition> [timeout]` waits until a condition is true (default timeout `10s`). `Expect <condition>` checks it at once. Use `text "re" [in "pane"]` or `agent "state" [in "pane"]` to check one pane. Other conditions include `pane "name"`, `gone "name"`, `focus "name"`, `panes N`, `workspace N` and `mode terminal|window`.
- `Run "cmd"` types a command line and presses Enter. `Source "file.tape"` includes another tape file.
- The first failed command stops the tape. Run `tuios tape play <file>` in a new tuios window, or run `tuios tape exec <file>` in a running daemon session. On a script error, `tuios tape exec` exits with a nonzero status. It reports the line and column. A runtime error in the main file can omit the file name.

[examples/actions_and_waits.tape](../examples/actions_and_waits.tape) shows `Action`, `Press`, `WaitFor`, `Expect`, and `Run`.
