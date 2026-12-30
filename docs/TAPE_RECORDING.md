# Tape Recording

The recording guide lives on the docs site: https://tuios.dev/docs/tape-recording

Record tapes inside tuios. Press `Ctrl+B T r`, enter a name, and press `Enter` to start recording. Press `Ctrl+B T s` to stop and save.

Run `tuios tape dir` to find the folder for saved tapes.
On Linux, this is `$XDG_DATA_HOME/tuios` or `~/.local/share/tuios`.

Use `tuios tape list` to list saved tapes.
Use `tuios tape show <name>` or `tuios tape delete <name>` to manage one.
To play a saved tape by name, press `Ctrl+B T m` and select it.
To play a file, run `tuios tape play <path/to/file.tape>`.

The recorder uses dedicated commands for common window actions, workspace changes and mode changes. It uses `Action <name>` for other recorded actions. Keys you type into a dialog are not recorded.
