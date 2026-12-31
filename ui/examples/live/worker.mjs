// The Worker: the curl tour, and the static site for a browser. The browser
// runs the gallery itself as WebAssembly (public/app.wasm), so the Worker
// holds no sessions. The tour is static too: gen draws it at build time into
// public/tour. This module streams it with a pause between pages. A pause
// costs no CPU time, so a tour request stays far under the 10 ms of the free
// plan.

const SIZES = [[160, 45], [120, 36], [100, 30], [80, 24]];
const PAGE_MS = 2000;
const enc = new TextEncoder();
const CLEAR = enc.encode("\x1b[H\x1b[2J");
const HOME = enc.encode("\x1b[H");
const CLI = ["curl/", "wget/", "httpie/", "xh/", "powershell", "fetch"];

function isBrowser(req) {
  const ua = (req.headers.get("user-agent") || "").toLowerCase();
  if (CLI.some((p) => ua.includes(p))) return false;
  return (req.headers.get("accept") || "").includes("text/html");
}

function int(v, def, lo, hi) {
  const n = parseInt(v, 10);
  return Number.isFinite(n) ? Math.min(Math.max(n, lo), hi) : def;
}

function split(bytes) {
  const pages = [];
  for (let start = 0; start <= bytes.length; ) {
    let end = bytes.indexOf(0, start);
    if (end < 0) end = bytes.length;
    pages.push(bytes.subarray(start, end));
    start = end + 1;
  }
  return pages;
}

async function tour(req, env, url) {
  const cols = int(url.searchParams.get("cols"), 100, 40, 300);
  const rows = int(url.searchParams.get("rows"), 30, 12, 100);
  const theme = url.searchParams.get("theme") === "light" ? "light" : "dark";
  const size = SIZES.find(([w, h]) => w <= cols && h <= rows);
  if (!size) {
    return new Response("The terminal is too small.\nUse at least 80 columns and 24 rows.\n", { status: 400 });
  }
  const [w, h] = size;
  const res = await env.ASSETS.fetch(new URL(`/tour/${theme}-${w}x${h}.ans`, url));
  if (!res.ok) return new Response("The tour is not built.\n", { status: 500 });
  const pages = split(new Uint8Array(await res.arrayBuffer()));
  let i = 0;
  let timer = 0;
  const body = new ReadableStream({
    start(c) {
      c.enqueue(CLEAR);
      const step = () => {
        if (i < pages.length) {
          c.enqueue(HOME);
          c.enqueue(pages[i++]);
          timer = setTimeout(step, PAGE_MS);
          return;
        }
        c.enqueue(enc.encode(`\x1b[0m\r\n\r\nTry it live in a browser: https://${url.host}\r\nWrite TML in the playground: https://${url.host}/play\r\n\r\n`));
        c.close();
      };
      step();
    },
    cancel() {
      clearTimeout(timer);
      i = pages.length;
    },
  });
  return new Response(body, {
    headers: { "content-type": "text/plain; charset=utf-8", "cache-control": "no-store", "x-content-type-options": "nosniff" },
  });
}

export default {
  async fetch(req, env) {
    const url = new URL(req.url);
    if (req.method === "GET" && (url.pathname === "/tour" || (url.pathname === "/" && !isBrowser(req)))) {
      return tour(req, env, url);
    }
    const res = await env.ASSETS.fetch(req);
    if (url.pathname !== "/") return res;
    const out = new Response(res.body, res);
    out.headers.set("vary", "User-Agent, Accept");
    // The docs at tuios.dev show the gallery in a frame. localhost is for a
    // docs server on a laptop.
    out.headers.set("content-security-policy", "frame-ancestors 'self' https://tuios.dev http://localhost:*");
    return out;
  },
};
