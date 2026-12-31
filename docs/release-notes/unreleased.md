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
