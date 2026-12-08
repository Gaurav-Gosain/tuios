// The terminal of sip over TRP: a client transport module for sip's page.
//
// tuios-web names this file in sip's Config.ClientTransport. sip imports it
// before it connects and tries it ahead of WebTransport and WebSocket. It
// carries one pane: sip input goes to the pane, a sip resize holds the pane at
// the size of the grid, and the output of the pane comes back as sip output.
//
// It is used only when the address asks for it, with ?trp, and optionally
// ?session=NAME and ?window=ID. With no ?trp, start fails at once and sip
// uses its own transports, which carry the full tuios screen. When TRP cannot
// connect (no WebTransport, no TRP server, a key that is not authorized), sip
// falls back the same way. The page at /trp/ shows the key of this browser.

const params = new URLSearchParams(location.search);

// The size lease of the daemon ends after 30 seconds. Renew it well before.
const LEASE_RENEW_MS = 10_000;

// How long a lease may take to resize the pane before the grid goes back to
// the size the pane has. The daemon applies leases at most every 100 ms.
const LEASE_SETTLE_MS = 500;

const MSG_INPUT = 0x30;
const MSG_OUTPUT = 0x31;
const MSG_RESIZE = 0x32;
const MSG_TITLE = 0x35;
const MSG_CLOSE = 0x37;

// Kept between connection attempts, so a reconnect resumes the TRP session
// and the pane stream from where it stopped.
const state = {
  asked: params.has("trp"),
  session: params.get("session") || "",
  window: params.get("window") || "",
  resumeToken: undefined,
  seq: 0n,
  bootId: "",
  connects: 0,
  resumes: 0,
  sessionResumed: false,
  streamMode: "",
  lease: null,
  error: "",
};
const debug = { state, drop: () => {} };
window.tuiosSipTRP = debug;

const encoder = new TextEncoder();
const decoder = new TextDecoder();

function message(type, body) {
  const b = typeof body === "string" ? encoder.encode(body) : body;
  const m = new Uint8Array(b.length + 1);
  m[0] = type;
  m.set(b, 1);
  return m;
}

let sdkPromise = null;
function sdk() {
  sdkPromise ||= import("./sdk/index.js");
  return sdkPromise;
}

async function info() {
  const r = await fetch(new URL("info", import.meta.url), { cache: "no-store" });
  if (!r.ok) throw new Error(`tuios-web answered ${r.status} for the TRP info`);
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

export default function transport(ctx) {
  let sink = null;
  let client = null;
  let pane = null;
  let closed = false;
  let renew = null;
  let settle = null;
  // The size the grid asked for last, so a pane resize can be handed to sip
  // as its answer to that request.
  let asked = null;

  const deliver = (m) => { if (sink && !closed) sink.data(m); };

  // Make the grid take the size of the pane. sip applies a resize from the
  // server only as the answer to the size the grid asked for last.
  const follow = (cols, rows) => {
    if (!cols || !rows) return;
    const a = asked || ctx.size() || { cols, rows };
    deliver(message(MSG_RESIZE, JSON.stringify({ cols, rows, askedCols: a.cols, askedRows: a.rows })));
  };

  const lease = (cols, rows) => {
    if (!pane || closed) return;
    state.lease = { cols, rows };
    pane.lease(cols, rows).catch(() => {});
  };

  async function pump() {
    let why;
    try {
      for await (const f of pane) {
        if (closed) return;
        switch (f.kind) {
          case "snapshot":
            state.seq = f.seq;
            follow(f.cols, f.rows);
            // A snapshot is the whole screen. Reset the grid first, as the
            // page at /trp/ does.
            deliver(message(MSG_OUTPUT, new Uint8Array([0x1b, 0x63])));
            deliver(message(MSG_OUTPUT, f.data));
            break;
          case "output":
            state.seq = f.seq;
            deliver(message(MSG_OUTPUT, f.data));
            break;
          case "resize":
            state.seq = f.seq;
            follow(f.cols, f.rows);
            break;
          case "exit":
            deliver(message(MSG_CLOSE, ""));
            return;
        }
      }
    } catch (e) {
      why = e instanceof Error ? e : new Error(String(e));
      state.error = why.message;
    }
    if (!closed && sink) sink.closed(why || new Error("the TRP pane stream ended"));
  }

  return {
    name: "TRP",
    async start(s) {
      if (!state.asked) throw new Error("TRP is not asked for: add ?trp to the address");
      const { Client, browserKey, dialWebTransport, hasWebTransport } = await sdk();
      if (!hasWebTransport()) throw new Error("this browser has no WebTransport");
      const conf = await info();
      if (!conf.running) throw new Error(conf.message || "no TRP server runs on this machine");
      const key = await browserKey("tuios-trp", "tuios-web");
      debug.key = key.authorizedKey();
      const url = `https://${location.hostname}:${conf.port}/trp`;
      const conn = await dialWebTransport(url, { certHash: conf.cert_hash });
      const size = asked || ctx.size();
      try {
        client = await Client.start(conn, {
          signers: [key],
          session: state.session,
          build: "tuios-web",
          resumeToken: state.resumeToken,
          timeoutMs: 15000,
        });
        state.resumeToken = client.resumeToken;
        state.sessionResumed = client.resumed;
        state.window = await pickWindow(client);
        // fit: with no tuios client on the session, the pane takes the size
        // of this grid. With a client, the lease only caps the layout size,
        // and the grid follows the pane through its resize frames.
        const opts = { fit: true };
        if (state.bootId) Object.assign(opts, { from_seq: Number(state.seq), boot_id: state.bootId });
        if (size && size.cols > 0 && size.rows > 0) Object.assign(opts, { lease_cols: size.cols, lease_rows: size.rows });
        pane = await client.streamPane(state.window, opts);
      } catch (e) {
        state.error = String(e && e.message || e);
        try { client ? client.close() : conn.close(0, ""); } catch {}
        client = null;
        throw e;
      }
      state.streamMode = String(pane.info.mode || "");
      state.bootId = String(pane.info.boot_id || state.bootId);
      state.connects++;
      if (state.connects > 1) state.resumes++;
      if (size) state.lease = { cols: size.cols, rows: size.rows };
      debug.drop = () => conn.close(0, "");
      sink = s;
      const title = String(pane.info.title || "");
      if (title) deliver(message(MSG_TITLE, title));
      follow(pane.cols, pane.rows);
      renew = setInterval(() => { if (state.lease) lease(state.lease.cols, state.lease.rows); }, LEASE_RENEW_MS);
      void pump();
    },
    send(msg) {
      if (!pane || closed || !msg || !msg.length) return;
      switch (msg[0]) {
        case MSG_INPUT:
          return pane.write(msg.subarray(1)).catch(() => {});
        case MSG_RESIZE: {
          let m;
          try { m = JSON.parse(decoder.decode(msg.subarray(1))); } catch { return; }
          if (m.cols > 0 && m.rows > 0) {
            asked = { cols: m.cols, rows: m.rows };
            lease(m.cols, m.rows);
            // A pane that a tuios client holds at a smaller size sends no
            // resize frame. Give the grid the size of the pane then.
            clearTimeout(settle);
            settle = setTimeout(() => {
              if (pane && !closed && asked && (pane.cols !== asked.cols || pane.rows !== asked.rows)) follow(pane.cols, pane.rows);
            }, LEASE_SETTLE_MS);
          }
          return;
        }
      }
      // A ping and the rest have no TRP form: the TRP connection keeps
      // itself alive.
    },
    close() {
      closed = true;
      sink = null;
      if (renew) clearInterval(renew);
      clearTimeout(settle);
      try { pane && pane.close(); } catch {}
      try { client && client.close(); } catch {}
      pane = null;
      client = null;
    },
  };
}
