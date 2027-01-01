# Copy files between machines

Open Files with Ctrl+B f. Press `\` to open the second side.
Drag files between machines or press `c` to copy them.

With `files` and `write`, you can copy to folders your account can write.
Confirm the path before you copy a protected file.
The default destination is Downloads. Existing files in Downloads/tuios stay there.

A program with `files` and either `open` or `write` can copy into your home folder.
Hidden entries directly under home and Git control folders stay protected.
A link with only `files` keeps its previous folder.
With `--conflict replace`, a program can replace an ordinary file in these folders.

Choose folders when you pair a device or make a transfer token.
Transfer tokens default to `~/Downloads/tuios`, including older tokens.

Existing `files_roots` lists still apply.
To restore the previous limit, set `files_roots = ["~/Downloads/tuios"]` in the host table on the receiving machine.

# Commands and scripts

- Use `tuios hold run` to reserve a checkout, file or phone while a command runs.
  A copy or move can fail if another pane holds the source or destination.
- Use the same `--request-id` when you retry a message on a linked machine.
  Use a new ID if you change the message.
- Read the command ID from `tuios list-windows --json`.
  Use `--command-id` with `tuios wait-for command-finished` and a window.
  The ID expires when the next command starts.
- Use `tuios ship commit --staged` to commit only the changes you staged.

# Panes and agents

- In Agents, you can edit a queued reply, remove it or send it now.
- Run `tuios tour` to list the tours.
  To hide tour offers, set `tours = false` in `[startup]`.
- Press `Ctrl+B Y` to toggle privacy in this client.
  Copies, captures and other clients still show the original text.
- The navigator can show panes in a grid.
