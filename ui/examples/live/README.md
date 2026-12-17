# live

The tuios/ui gallery, live on a Cloudflare Worker. It runs on the free plan.

- A browser gets a web terminal that runs the gallery in the page, as
  WebAssembly. Keys and the mouse never leave the page. The theme follows the
  light or dark setting of the system.
- `curl` gets a tour of the gallery pages, one page every 2 seconds, then
  the address of the browser page.

```sh
curl ui.tuios.dev
curl "ui.tuios.dev?cols=$COLUMNS&rows=$LINES"
curl "ui.tuios.dev?theme=light"
```

## How it works

- The page is the web terminal of [sip](https://github.com/Gaurav-Gosain/sip),
  the same client that `tuios-web` uses. build.sh copies its files into
  `public/static/`.
- `browser/` is the gallery for js/wasm. build.sh builds it into
  `public/app.wasm` with [marmot](https://github.com/Gaurav-Gosain/marmot).
  The page loads it with `wasm_exec.js`.
- The sip client opens a WebSocket at `/ws`. `live.js` replaces that socket
  with one that speaks the sip protocol to the gallery in memory.
- The gallery is a Bubble Tea program (`app.NewProgram` in
  `../gallery/app`). The same function takes any reader and writer, so a
  server can run the gallery on a WebSocket or an SSH channel too.
- `gen/` writes the page and the curl tour into `public/` when you build.
  It draws the tour at 80x24, 100x30, 120x36 and 160x45. `worker.mjs` sends
  the largest size that fits the size in the query.
- The Worker only sends static files. It holds no sessions, so there is no
  session limit and no state.

## Limits

- The program is only the gallery. There is no shell, no file access and no
  port forwarding.
- Telnet and plain SSH cannot reach a Worker. A Worker takes no direct TCP
  connections on the free plan.

## Build and deploy

You need marmot, Go and wrangler.

```sh
./build.sh           # writes public/
npx wrangler dev     # local, at http://localhost:8787
npx wrangler deploy
```

Set `MARMOT` to use another marmot binary. Set `COMPILER=go` to build
app.wasm with the go command. That file is about 50% larger and starts more
slowly.
