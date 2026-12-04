# Browser build (Learn tuios)

`cmd/tuios-wasm` is tuios compiled to WebAssembly for tuios.dev/learn, with a
fake shell (`internal/webshell`) in every pane and lesson events
(`internal/learn`). The page API and event contract are in
[cmd/tuios-wasm/README.md](../../cmd/tuios-wasm/README.md).

The lessons are data in `internal/learn/lessons`. Edit a track there, never
in tuios-docs.

```bash
cmd/tuios-wasm/build.sh out/                  # the files the docs site needs
node cmd/tuios-wasm/serve.mjs out/ 8765       # try it at http://127.0.0.1:8765
go test ./internal/webshell/ ./internal/learn/...
node cmd/tuios-wasm/smoke-lessons.mjs out/ frames/ basics  # a track by show me
```

A change to `internal/app` or `internal/input` can break the js build and no
native build. The learn-web job builds it.
