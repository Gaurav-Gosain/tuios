# Builds

## Inlining off in a shipped build

A shipped tuios is built with inlining off in the packages that
`scripts/noinline-packages.txt` lists. A package joins the list only when
nothing on a hot path calls into it: drawing a frame, input, the pty read
loop, and the daemon's pane streams.

## Tests of the ghostty backend

`go build -tags ghostty ./...` runs none of the backend's tests. Run them
with `just ghostty-test`, which builds libghostty-vt first (it needs zig).
