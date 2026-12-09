// A headless Chromium test of the browser build in a hidden tab. A hidden
// tab runs no animation frames, and tuios composes a frame only after the
// page drew the last one, or after 250 ms without a drawn frame. The test
// stops animation frames as a hidden tab does. During an animation tuios must
// still write a few frames a second, and not one for every frame it would
// draw. During a flood memory must stay bounded, and the page must draw the
// last frame when frames run again. The page's terminal itself
// writes on animation frames, so the test reads what tuios writes.
//
// Usage: node cmd/tuios-wasm/hidden.mjs <dir>
//
// Needs playwright-core, as smoke.mjs does (PLAYWRIGHT_CORE, CHROMIUM).
import { spawn } from 'node:child_process';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';

const here = path.dirname(fileURLToPath(import.meta.url));
const dir = path.resolve(process.argv[2] || path.join(here, '../../.wasm-build/site'));
const port = 8500 + Math.floor(Math.random() * 200);
const prompt = String.fromCodePoint(0x276f);

const modulePath = process.env.PLAYWRIGHT_CORE;
const { chromium } = await import(modulePath ? pathToFileURL(path.resolve(modulePath)).href : 'playwright-core');

const server = spawn(process.execPath, [path.join(here, 'serve.mjs'), dir, String(port)], { stdio: ['ignore', 'pipe', 'inherit'] });
await new Promise((resolve) => server.stdout.once('data', resolve));

const fail = (msg) => { throw new Error(msg); };

// Runs before the page: keeps the wasm instance for its memory size, and lets
// the test hold animation frames as a hidden tab does.
const probe = () => {
  const keep = (r) => { window.hiddenWasm = r.instance || r; return r; };
  const stream = WebAssembly.instantiateStreaming;
  WebAssembly.instantiateStreaming = (...a) => stream(...a).then(keep);
  const inst = WebAssembly.instantiate;
  WebAssembly.instantiate = (...a) => inst(...a).then(keep);
  const raf = window.requestAnimationFrame.bind(window);
  window.hiddenTab = { on: false, held: [], out: '', writes: 0 };
  const text = new TextDecoder();
  let ready;
  Object.defineProperty(window, 'onTuiosReady', {
    configurable: true,
    get: () => ready,
    set: (fn) => {
      ready = (api) => {
        const on = api.onOutput;
        api.onOutput = (cb) => on((b) => {
          if (window.hiddenTab.on) { window.hiddenTab.out += text.decode(b, { stream: true }); window.hiddenTab.writes++; }
          cb(b);
        });
        return fn(api);
      };
    },
  });
  window.requestAnimationFrame = (cb) => {
    if (window.hiddenTab.on) { window.hiddenTab.held.push(cb); return 0; }
    return raf(cb);
  };
};

let browser;
try {
  browser = await chromium.launch({ executablePath: process.env.CHROMIUM || undefined, args: ['--mute-audio'] });
  const context = await browser.newContext({ viewport: { width: 1400, height: 900 } });
  await context.addInitScript(probe);
  const page = await context.newPage();
  const logs = [];
  page.on('pageerror', (err) => logs.push('pageerror: ' + err.message));
  await page.goto(`http://127.0.0.1:${port}/?renderer=canvas`);
  await page.waitForFunction(() => window.tuiosTimings && window.tuiosTimings.firstFrame, null, { timeout: 60000 });

  let seen = 0;
  const waitEvent = async (type, match = '() => true', timeout = 30000) => {
    const handle = await page.waitForFunction(({ type, match, from }) => {
      const ok = eval(match);
      const i = window.tuiosEvents.findIndex((e, k) => k >= from && e.type === type && ok(e));
      return i >= 0 ? i : null;
    }, { type, match, from: seen }, { timeout });
    seen = (await handle.jsonValue()) + 1;
  };
  const memory = () => page.evaluate(() => window.hiddenWasm.exports.mem.buffer.byteLength);

  await page.locator('#terminal').click();
  await page.keyboard.press('n');
  await waitEvent('window.open');
  await page.keyboard.press('i');
  await waitEvent('mode', "(e) => e.data.to === 'terminal'");
  const before = await memory();

  await page.evaluate(() => { window.hiddenTab.on = true; });
  await page.evaluate(() => window.tuios.input('tree\r'.repeat(40) + 'echo "HID""DEN-7"\r'));
  for (let i = 0; i < 41; i++) await waitEvent('shell.command');
  await page.waitForFunction(() => window.hiddenTab.out.includes('HIDDEN-7'), null, { timeout: 3000 })
    .catch(async () => fail('with no animation frames, tuios did not write the last output within 3 s (' + await page.evaluate(() => window.hiddenTab.out.length + ' bytes: ' + JSON.stringify(window.hiddenTab.out.slice(-300))) + ')'));
  const hidden = await page.evaluate(() => window.hiddenTab.held.length);
  const during = await memory();

  await page.evaluate(() => {
    window.hiddenTab.on = false;
    const held = window.hiddenTab.held.splice(0);
    for (const cb of held) window.requestAnimationFrame(cb);
  });
  await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
  await page.waitForTimeout(500);
  const tail = await page.evaluate(() => {
    const b = window.webterm.xterm.buffer.active;
    const rows = [];
    for (let i = b.baseY; i < b.baseY + window.webterm.rows; i++) rows.push(b.getLine(i)?.translateToString(true) || '');
    return rows;
  });
  const at = tail.findIndex((l) => l.includes('HIDDEN-7'));
  if (at < 0) fail('after frames ran again, the screen does not show the last output:\n' + tail.join('\n'));
  if (!tail.slice(at + 1).some((l) => l.includes(prompt))) fail('after frames ran again, no prompt follows the last output:\n' + tail.join('\n'));
  const state = await page.evaluate(() => window.tuios.state());
  if (state.totalWindows !== 1) fail('unexpected state ' + JSON.stringify(state));

  // An animation with frames held: a few frames a second, not sixty.
  await page.evaluate(() => window.tuios.input('cmatrix\r'));
  await page.waitForTimeout(1000);
  await page.evaluate(() => { window.hiddenTab.writes = 0; window.hiddenTab.on = true; });
  await page.waitForTimeout(2000);
  const rain = await page.evaluate(() => {
    window.hiddenTab.on = false;
    const held = window.hiddenTab.held.splice(0);
    for (const cb of held) window.requestAnimationFrame(cb);
    return window.hiddenTab.writes;
  });
  await page.evaluate(() => window.tuios.input('q'));
  if (rain < 4) fail(`with no animation frames, the animation wrote ${rain} frames in 2 s; tuios stopped instead of drawing a few a second`);
  if (rain > 20) fail(`with no animation frames, the animation wrote ${rain} frames in 2 s; tuios drew frames nobody can see`);

  const grew = during - before;
  if (grew > 64 << 20) fail(`the wasm memory grew by ${grew} bytes while frames were held`);
  if (hidden > 400) fail(`${hidden} animation frame callbacks waited while frames were held`);
  if (logs.length) fail(logs.join('\n'));
  console.log(`hidden ok: ${hidden} frame callbacks held, wasm memory ${before} -> ${during} bytes, ${rain} frames written in 2 s of animation with frames held`);
} finally {
  if (browser) await browser.close();
  server.kill();
}
