# live

The tuios/ui gallery, live on a Cloudflare Worker. The Worker is Go, built
with [marmot](https://github.com/Gaurav-Gosain/marmot). It runs on the free
plan.

- A browser gets a web terminal that runs the gallery. Keys and the mouse
  work. The theme follows the light or dark setting of the system.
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
  `public/static/`. Cloudflare serves them as static assets.
- The page opens a WebSocket at `/ws` and speaks the sip protocol.
  `workers.Listen("/ws")` gives each socket to Go. All sockets live in one
  Durable Object, so one Go program serves every session.
- Each session runs the gallery as a Bubble Tea program (`app.NewProgram` in
  `../gallery/app`). The same function takes any reader and writer, so an
  SSH server can serve the gallery too.
- The curl tour comes from `tour/`. gentour draws it at 80x24, 100x30,
  120x36 and 160x45 when you build. The Worker sends the largest size that
  fits the size in the query. A smaller size is drawn when it is asked.

## Limits

- At most 30 sessions at a time. A new session after that gets a message and
  closes.
- A session closes after 5 minutes with no input.
- The program is only the gallery. There is no shell, no file access and no
  port forwarding.
- Telnet and plain SSH cannot reach a Worker. A Worker takes no direct TCP
  connections on the free plan.

## Build and deploy

You need marmot, Go and wrangler.

```sh
./build.sh           # writes tour/, dist/ and public/
npx wrangler dev     # local, at http://localhost:8787
npx wrangler deploy
```

Set `MARMOT` to use another marmot binary.
