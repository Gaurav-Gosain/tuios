# Generated files

Some packages embed an archive that `go generate` packs from the files beside
it. A test in each package fails when the archive and the files differ, and
names the command to run.

Rebase with `scripts/rebase.sh origin/main`. It regenerates every packed
archive at each stop where only archives conflict.

A JSON verb has two parts. The Go registry entry holds the handler and each
field with its type. The `.verbs.json` file beside the Go file that
registers the verb holds the text: the description of the verb and of each
field, and the examples. Edit both in one change, then run
`go generate ./internal/session`.
