// The terminal of sip over TRP in headless Chrome: the page at / of
// tuios-web with ?trp, where sip carries one pane through the client
// transport module trpweb/sip-transport.js.
//
// e2e/tui/trp_sip_test.go runs this with a real daemon and tuios-web. It is
// not a Playwright test file: the Go test owns the servers and reads the
// result.
//
// Environment: TRP_WEB_BASE (the root of tuios-web, with a trailing slash),
// TRP_QUERY (the session and window to show), TRP_AUTHORIZED_KEYS (the file
// the server reads), TRP_OUT (the folder for screenshots and the result) and
// TUIOS_CHROMIUM (the browser).

import { chromium } from "@playwright/test";
import { appendFileSync, mkdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";

const base = process.env.TRP_WEB_BASE;
const query = process.env.TRP_QUERY || "";
const keys = process.env.TRP_AUTHORIZED_KEYS;
const out = process.env.TRP_OUT;
if (!base || !keys || !out) throw new Error("TRP_WEB_BASE, TRP_AUTHORIZED_KEYS and TRP_OUT are required");
mkdirSync(out, { recursive: true });
const trpURL = base + "?trp&renderer=canvas&" + query;

const result = { steps: [] };
const pass = (name, detail = {}) => {
  result.steps.push({ name, ...detail });
  console.log(`PASS ${name}`);
};

const args = [
  "--use-gl=angle",
  "--use-angle=swiftshader",
  "--enable-unsafe-swiftshader",
  "--force-device-scale-factor=1",
];

const browser = await chromium.launch({ executablePath: process.env.TUIOS_CHROMIUM || undefined, headless: true, args });
const page = await browser.newPage({ viewport: { width: 1100, height: 700 } });
const logs = [];
page.on("console", (m) => logs.push(`${m.type()}: ${m.text()}`));
page.on("pageerror", (e) => logs.push(`pageerror: ${e.message}`));

const state = () => page.evaluate(() => {
  const d = window.tuiosSipTRP;
  const t = window.sipTerm;
  let grid = null;
  try { grid = t && t.term; } catch { grid = null; }
  return {
    ...(d ? { ...d.state, resumeToken: undefined, seq: String(d.state.seq) } : {}),
    module: !!d,
    connected: !!(t && t.connected),
    transport: t ? t.currentTransport : "",
    cols: grid ? grid.cols : 0,
    rows: grid ? grid.rows : 0,
    status: document.getElementById("status-text")?.textContent || "",
  };
});
const screen = () => page.evaluate(() => {
  const b = window.sipTerm.term.buffer.active;
  const rows = [];
  for (let i = 0; i < b.length; i++) rows.push(b.getLine(i)?.translateToString(true) ?? "");
  return rows.join("\n");
});
async function until(what, fn, ms = 20000) {
  const end = Date.now() + ms;
  let last;
  while (Date.now() < end) {
    last = await fn();
    if (last) return last;
    await page.waitForTimeout(100);
  }
  throw new Error(`timed out waiting for ${what}; state ${JSON.stringify(await state().catch(() => ({})))}`);
}
async function shot(name) {
  const file = join(out, name + ".png");
  await page.screenshot({ path: file });
  result.steps.at(-1).screenshot = name + ".png";
}
async function type(text) {
  await page.locator(".xterm-helper-textarea").focus();
  await page.keyboard.type(text);
  await page.keyboard.press("Enter");
}

try {
  // An unknown key: TRP refuses it and sip falls back.
  await page.goto(trpURL);
  const key = await until("the browser key", () => page.evaluate(() => window.tuiosSipTRP?.key));
  await until("the fallback after the refusal", async () => {
    const s = await state();
    return s.connected && s.transport !== "TRP" && s.error;
  });
  const s1 = await state();
  if (s1.connects !== 0) throw new Error("the unknown key connected over TRP");
  pass("unknown key refused and the page fell back", { transport: s1.transport, error: s1.error, key: key.split(" ").slice(0, 2).join(" ") });
  await shot("1-fallback");

  appendFileSync(keys, key + "\n");
  await page.goto(trpURL);
  await until("the TRP connection", async () => {
    const s = await state();
    return s.connected && s.transport === "TRP";
  });
  const s2 = await state();
  if (s2.status !== "Connected (TRP)") throw new Error(`the status line says ${s2.status}`);
  pass("connected over TRP", { window: s2.window, mode: s2.streamMode, status: s2.status });

  await until("a shell prompt", async () => (await screen()).includes("$"));
  await type("echo sip-trp-$((6*7))");
  await until("the output of the first command", async () => (await screen()).includes("sip-trp-42"));
  pass("typed and saw the output");
  await shot("2-typed");

  // A smaller window: the grid shrinks, the module holds the pane at that
  // size, and the program in the pane reads the new size.
  await page.setViewportSize({ width: 760, height: 420 });
  const small = await until("the smaller grid", async () => {
    const s = await state();
    return s.cols > 0 && s.cols < s2.cols && s.rows < s2.rows ? s : null;
  });
  const want = `size-${small.rows}x${small.cols}`;
  await until("the pane at the size of the grid", async () => {
    await type("echo size-$(stty size | tr ' ' x)");
    await page.waitForTimeout(400);
    return (await screen()).includes(want);
  }, 15000);
  pass("the pane follows the grid", { cols: small.cols, rows: small.rows, lease: (await state()).lease });
  await shot("3-resized");

  await page.evaluate(() => window.tuiosSipTRP.drop());
  await until("the reconnect", async () => {
    const s = await state();
    return s.resumes >= 1 && s.connected && s.transport === "TRP";
  });
  const s3 = await state();
  if (!s3.sessionResumed) throw new Error("the server did not resume the TRP session");
  if (s3.streamMode !== "resume") throw new Error(`the pane stream started with ${s3.streamMode}, not resume`);
  if (!(await screen()).includes("sip-trp-42")) throw new Error("the screen lost the output from before the cut");
  pass("resumed after the cut", { sessionResumed: s3.sessionResumed, streamMode: s3.streamMode, seq: s3.seq });

  await type("echo after-cut-$((7*8))");
  await until("the output after the cut", async () => (await screen()).includes("after-cut-56"));
  pass("typed after the resume and saw the output");
  await shot("4-resumed");
  result.state = await state();

  // With no ?trp the module stands aside, even with the key authorized now
  // and the same session and window in the address, and sip carries the
  // whole tuios screen over its own transport.
  await page.goto(base + "?renderer=canvas&" + query);
  await until("the plain page to connect", async () => (await state()).connected);
  await page.waitForTimeout(1000);
  const s4 = await state();
  if (!s4.module) throw new Error("the page did not load the TRP module");
  if (s4.connects !== 0) throw new Error(`the TRP module connected ${s4.connects} times without ?trp`);
  if (s4.transport === "TRP") throw new Error("the plain page went over TRP");
  pass("the plain page stays on its own transport", { transport: s4.transport, error: s4.error });
  await shot("5-plain");
  result.ok = true;
} catch (e) {
  result.ok = false;
  result.error = String(e?.stack || e);
  console.log(`FAIL ${e?.message || e}`);
  await page.screenshot({ path: join(out, "failure.png") }).catch(() => {});
  process.exitCode = 1;
} finally {
  result.console = logs;
  writeFileSync(join(out, "result.json"), JSON.stringify(result, null, 2));
  await browser.close();
}
