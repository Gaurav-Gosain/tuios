// live.js runs the gallery in the page. app.wasm is the gallery built for
// js/wasm. The sip client opens a WebSocket at "ws". This file replaces
// that socket with one that talks to the gallery in memory, so a key never
// leaves the page. Load it after wasm_exec.js and before terminal.js. A page
// that sets window.liveWasm loads that file in place of app.wasm, and a page
// that sets window.liveStart runs that function in place of galleryStart.
"use strict";

(() => {
  const Real = window.WebSocket;
  const go = new Go();
  const ready = WebAssembly.instantiateStreaming(fetch(window.liveWasm || "app.wasm"), go.importObject).then(({ instance }) => {
    go.run(instance);
  });
  const enc = new TextEncoder();
  const bytes = (d) =>
    typeof d === "string" ? enc.encode(d) : d instanceof ArrayBuffer ? new Uint8Array(d) : new Uint8Array(d.buffer, d.byteOffset, d.byteLength);

  // One gallery runs per page. The sip client can open a new socket, for
  // example when the touch key bar changes the layout. The new socket then
  // takes over the running gallery, which keeps its state.
  let app = null;
  let current = null;
  const sink = (u) => {
    if (u === null) app = null;
    if (current) current.write(u);
  };

  class Local {
    constructor(url, protocols) {
      if (!/\/ws(\?|$)/.test(String(url))) return new Real(url, protocols);
      this.url = String(url);
      this.readyState = 0;
      this.binaryType = "blob";
      this.protocol = "";
      this.extensions = "";
      this.bufferedAmount = 0;
      this.out = [];
      ready.then(
        () => {
          if (this.readyState !== 0) return;
          this.readyState = 1;
          this.onopen && this.onopen({ type: "open" });
        },
        (err) => {
          console.error("live: cannot start the gallery", err);
          this.readyState = 3;
          this.onerror && this.onerror({ type: "error" });
          this.onclose && this.onclose({ type: "close", code: 1011, reason: "", wasClean: false });
        },
      );
    }

    emit(type, payload) {
      const b = new Uint8Array(1 + payload.length);
      b[0] = type.charCodeAt(0);
      b.set(payload, 1);
      this.onmessage && this.onmessage({ type: "message", data: b.buffer });
    }

    write(u) {
      if (u === null) {
        if (this.readyState === 1) this.emit("7", new Uint8Array(0));
        return;
      }
      if (this.out.push(u) > 1) return;
      queueMicrotask(() => {
        const parts = this.out;
        this.out = [];
        let n = 0;
        for (const p of parts) n += p.length;
        const all = new Uint8Array(n);
        n = 0;
        for (const p of parts) all.set(p, n), (n += p.length);
        if (this.readyState === 1) this.emit("1", all);
      });
    }

    send(data) {
      if (this.readyState !== 1) return;
      const b = bytes(data);
      if (b.length === 0) return;
      const type = String.fromCharCode(b[0]);
      const p = b.subarray(1);
      if (type === "0") {
        if (current === this && app) app.input(p);
      } else if (type === "2") {
        let sz;
        try {
          sz = JSON.parse(new TextDecoder().decode(p));
        } catch {
          return;
        }
        const cols = Math.min(Math.max(sz.cols | 0, 20), 300);
        const rows = Math.min(Math.max(sz.rows | 0, 8), 100);
        if (this.size) {
          this.size = [cols, rows];
          return;
        }
        if (current === this) {
          app && app.resize(cols, rows);
          return;
        }
        // The client can send a size before it resizes the terminal. Wait
        // for the next frame, so the first output meets the final size.
        this.size = [cols, rows];
        this.emit("6", enc.encode(JSON.stringify({ readOnly: false, maxCols: 300, maxRows: 100, maxCells: 30000 })));
        requestAnimationFrame(() => {
          const [c, r] = this.size;
          this.size = null;
          if (this.readyState !== 1) return;
          current = this;
          if (app) app.redraw(c, r);
          else app = (window.liveStart || window.galleryStart)(c, r, sink);
        });
      }
    }

    close() {
      if (this.readyState >= 2) return;
      this.readyState = 3;
      if (current === this) current = null;
      this.onclose && this.onclose({ type: "close", code: 1000, reason: "", wasClean: true });
    }
  }
  Local.CONNECTING = 0;
  Local.OPEN = 1;
  Local.CLOSING = 2;
  Local.CLOSED = 3;
  window.WebSocket = Local;
})();
