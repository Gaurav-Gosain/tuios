// The tuios terminal over TRP, in a browser: the TypeScript SDK on
// WebTransport, with the browser's own SSH key, drawn with the terminal of
// sip. The terminal at / stays the WebSocket fallback.

import { Client, ConnectionClosed, NotAuthorized, browserKey, dialWebTransport, hasWebTransport } from "./sdk/index.js";

const $ = (id) => document.getElementById(id);
const params = new URLSearchParams(location.search);
const RETRY_MS = [250, 500, 1000, 2000, 4000];

const state = {
  transport: "",
  connects: 0,
  resumes: 0,
  sessionResumed: false,
  streamMode: "",
  window: params.get("window") || "",
  session: params.get("session") || "",
  seq: 0n,
  bootId: "",
  error: "",
};
window.tuiosTRP = { state, drop: () => {}, screen: () => "" };

function status(text, kind = "connecting") {
  const el = $("status");
  el.textContent = text;
  el.dataset.state = kind;
}

function message(text, kind = "info") {
  const el = $("message");
  el.hidden = !text;
  el.textContent = text;
  el.dataset.state = kind;
}

const term = new window.WebTerm.WebTerm({
  fontFamily: '"JetBrainsMono Nerd Font Mono", monospace',
  fontSize: 14,
  fonts: [
    { source: "url(../static/fonts/JetBrainsMonoNerdFontMono-Regular.woff2)", weight: "400", style: "normal" },
    { source: "url(../static/fonts/JetBrainsMonoNerdFontMono-Bold.woff2)", weight: "700", style: "normal" },
  ],
  theme: { background: "#1e1e2e", foreground: "#cdd6f4", cursor: "#f5e0dc" },
  cursorBlink: false,
  scrollback: 5000,
  renderer: { prefer: params.get("renderer") || "auto" },
});

window.tuiosTRP.screen = () => {
  const b = term.xterm.buffer.active;
  const rows = [];
  for (let i = 0; i < b.length; i++) rows.push(b.getLine(i)?.translateToString(true) ?? "");
  return rows.join("\n");
};

let pane = null;
const transport = {
  name: "trp",
  start() { return Promise.resolve(); },
  send(bytes) { return pane ? pane.write(bytes).catch(() => {}) : Promise.resolve(); },
  close() {},
};

async function info() {
  const r = await fetch("info", { cache: "no-store" });
  return r.json();
}

async function pickWindow(client) {
  if (state.window) return state.window;
  const res = await client.call("list-windows", state.session ? { session: state.session } : {});
  const list = Array.isArray(res) ? res : (res && (res.windows || res.items)) || [];
  const w = list.find((x) => x.focused) || list[0];
  if (!w) throw new Error("The session has no window to show.");
  return String(w.id || w.window || w.name);
}

async function showPane(client) {
  const opts = state.bootId ? { from_seq: Number(state.seq), boot_id: state.bootId } : {};
  pane = await client.streamPane(state.window, opts);
  state.streamMode = String(pane.info.mode || "");
  state.bootId = String(pane.info.boot_id || state.bootId);
  $("pane").textContent = String(pane.info.title || pane.info.window || state.window);
  if (pane.cols && pane.rows) term.xterm.resize(pane.cols, pane.rows);
  for await (const f of pane) {
    switch (f.kind) {
      case "snapshot":
        term.xterm.reset();
        if (f.cols && f.rows) term.xterm.resize(f.cols, f.rows);
        term.write(f.data);
        state.seq = f.seq;
        break;
      case "output":
        term.write(f.data);
        state.seq = f.seq;
        break;
      case "resize":
        term.xterm.resize(f.cols, f.rows);
        state.seq = f.seq;
        break;
      case "exit":
        message(`The pane closed: ${f.reason}`);
        return "exit";
    }
  }
  return "end";
}

async function connectOnce(key, conf) {
  const url = `https://${location.hostname}:${conf.port}/trp`;
  const conn = await dialWebTransport(url, { certHash: conf.cert_hash });
  const client = await Client.start(conn, {
    signers: [key],
    session: state.session,
    build: "tuios-web",
    resumeToken: state.resumeToken,
    timeoutMs: 15000,
  });
  state.resumeToken = client.resumeToken;
  state.sessionResumed = client.resumed;
  state.transport = conn.kind;
  state.connects++;
  if (state.connects > 1) state.resumes++;
  window.tuiosTRP.drop = () => conn.close(0, "");
  status("Connected over WebTransport", "connected");
  message("");
  state.window = await pickWindow(client);
  const why = await showPane(client);
  client.close();
  return why;
}

async function main() {
  await term.open($("terminal"));
  term.attach(transport);
  const key = await browserKey("tuios-trp", "tuios-web");
  $("key-line").textContent = key.authorizedKey();
  window.tuiosTRP.key = key.authorizedKey();
  $("key-button").onclick = () => { $("key-panel").hidden = !$("key-panel").hidden; };
  $("key-copy").onclick = () => navigator.clipboard.writeText(key.authorizedKey()).catch(() => {});
  if (!hasWebTransport()) {
    status("No WebTransport", "failed");
    message("This browser has no WebTransport. Use the terminal at / in its place.", "failed");
    return;
  }
  let attempt = 0;
  for (;;) {
    let conf;
    try {
      conf = await info();
    } catch {
      conf = { running: false, message: "Cannot reach tuios-web." };
    }
    if (!conf.running) {
      status("Not connected", "failed");
      message(conf.message || "No TRP server runs on this machine.", "failed");
      return;
    }
    try {
      const why = await connectOnce(key, conf);
      if (why === "exit") { status("Not connected", "failed"); return; }
      attempt = 0;
    } catch (e) {
      state.error = String(e && e.message || e);
      if (e instanceof NotAuthorized) {
        status("Key not accepted", "failed");
        $("key-panel").hidden = false;
        message("The server did not accept the key of this browser.", "failed");
        return;
      }
      if (!(e instanceof ConnectionClosed)) message(state.error, "failed");
    }
    pane = null;
    status("Connection lost. Connecting again", "connecting");
    await new Promise((r) => setTimeout(r, RETRY_MS[Math.min(attempt++, RETRY_MS.length - 1)]));
  }
}

main().catch((e) => {
  state.error = String(e && e.message || e);
  status("Not connected", "failed");
  message(state.error, "failed");
});
