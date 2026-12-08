// The tuios terminal over TRP in headless Chrome: the page at /trp/ of
// tuios-web, the TypeScript SDK on WebTransport and a WebCrypto key.
//
// e2e/tui/trp_webtransport_test.go runs this with a real daemon, tuios
// server --listen and tuios-web. It is not a Playwright test file: the Go
// test owns the servers and reads the result.
//
// Environment: TRP_WEB_URL (the /trp/ page), TRP_AUTHORIZED_KEYS (the file
// the server reads), TRP_OUT (the folder for screenshots and the result) and
// TUIOS_CHROMIUM (the browser). The browser runs with no flag that changes
// certificate checks: the page pins the certificate by its hash, as it does
// for a person.

import { chromium } from "@playwright/test";
import { appendFileSync, mkdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";

const url = process.env.TRP_WEB_URL;
const keys = process.env.TRP_AUTHORIZED_KEYS;
const out = process.env.TRP_OUT;
if (!url || !keys || !out) throw new Error("TRP_WEB_URL, TRP_AUTHORIZED_KEYS and TRP_OUT are required");
mkdirSync(out, { recursive: true });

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

const state = () => page.evaluate(() => ({ ...window.tuiosTRP.state, resumeToken: undefined, seq: String(window.tuiosTRP.state.seq), status: document.getElementById("status").textContent }));
const screen = () => page.evaluate(() => window.tuiosTRP.screen());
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

try {
  await page.goto(url);
  const key = await until("the browser key", () => page.evaluate(() => window.tuiosTRP?.key));
  await until("the refusal of an unknown key", async () => (await state()).status === "Key not accepted");
  pass("unknown key refused", { key: key.split(" ").slice(0, 2).join(" ") });
  await shot("1-key-refused");

  appendFileSync(keys, key + "\n");
  await page.reload();
  await until("the connection", async () => (await state()).status === "Connected over WebTransport");
  const s1 = await state();
  if (s1.transport !== "webtransport") throw new Error(`the transport is ${s1.transport}`);
  pass("connected over WebTransport", { window: s1.window, mode: s1.streamMode });

  await until("a shell prompt", async () => (await screen()).includes("$"));
  await page.locator("#terminal").click();
  await page.keyboard.type("echo trp-web-$((6*7))");
  await page.keyboard.press("Enter");
  await until("the output of the first command", async () => (await screen()).includes("trp-web-42"));
  pass("typed and saw the output");
  await shot("2-typed");

  await page.evaluate(() => window.tuiosTRP.drop());
  await until("the reconnect", async () => {
    const s = await state();
    return s.resumes >= 1 && s.status === "Connected over WebTransport";
  });
  const s2 = await state();
  if (!s2.sessionResumed) throw new Error("the server did not resume the TRP session");
  if (s2.streamMode !== "resume") throw new Error(`the pane stream started with ${s2.streamMode}, not resume`);
  if (!(await screen()).includes("trp-web-42")) throw new Error("the screen lost the output from before the cut");
  pass("resumed after the cut", { sessionResumed: s2.sessionResumed, streamMode: s2.streamMode, seq: s2.seq });

  await page.keyboard.type("echo after-cut-$((7*8))");
  await page.keyboard.press("Enter");
  await until("the output after the cut", async () => (await screen()).includes("after-cut-56"));
  pass("typed after the resume and saw the output");
  await shot("3-resumed");
  result.state = await state();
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
