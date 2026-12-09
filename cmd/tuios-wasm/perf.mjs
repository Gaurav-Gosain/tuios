// A headless Chromium measure of the browser build: wasm size, start time,
// key latency, frame times and where the main thread spends its time, while a
// lesson types, while output floods a pane, while an animation runs and while
// the mouse wheel scrolls a pane.
//
// Usage: node cmd/tuios-wasm/perf.mjs <dir> [out.json] [--renderer=NAME] [--gpu] [--budget=FILE]
//
//   --renderer  passes ?renderer=NAME (webgl, canvas, dom, vtgl) to the page.
//               Without it the page picks, as tuios.dev/learn does.
//   --gpu       asks Chromium for the GPU. Without it headless Chromium draws
//               WebGL in software (SwiftShader), as on a machine with no GPU.
//   --budget    checks the result against FILE (perf-budget.json) and exits 1
//               when a number is over its limit.
//
// PERF_TOP=1 also prints the functions with the most time, PERF_CALLERS=RE
// the call chains of the functions RE matches, and PERF_TRACE=1 the browser's
// own main thread work by name. Build the wasm without -s -w to see Go names.
//
// Needs playwright-core, as smoke.mjs does (PLAYWRIGHT_CORE, CHROMIUM).
import { spawn } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';

const here = path.dirname(fileURLToPath(import.meta.url));
const args = process.argv.slice(2);
const flag = (name) => args.find((a) => a.startsWith('--' + name))?.split('=')[1] ?? (args.includes('--' + name) ? true : undefined);
const pos = args.filter((a) => !a.startsWith('--'));
const dir = path.resolve(pos[0] || path.join(here, '../../.wasm-build/site'));
const outFile = pos[1];
const renderer = flag('renderer');
const budgetFile = flag('budget');
const gpu = !!flag('gpu');
const port = 8900 + Math.floor(Math.random() * 90);

const modulePath = process.env.PLAYWRIGHT_CORE;
const { chromium } = await import(modulePath ? pathToFileURL(path.resolve(modulePath)).href : 'playwright-core');

const server = spawn(process.execPath, [path.join(here, 'serve.mjs'), dir, String(port)], { stdio: ['ignore', 'pipe', 'inherit'] });
await new Promise((resolve) => server.stdout.once('data', resolve));

const fileSize = (f) => { try { return fs.statSync(path.join(dir, f)).size; } catch { return null; } };
const manifest = JSON.parse(fs.readFileSync(path.join(dir, 'manifest.json'), 'utf8'));
const pct = (xs, p) => { if (!xs.length) return null; const s = [...xs].sort((a, b) => a - b); return +s[Math.min(s.length - 1, Math.floor(p * s.length))].toFixed(1); };
const mean = (xs) => xs.length ? +(xs.reduce((a, b) => a + b, 0) / xs.length).toFixed(1) : null;

// Runs in the page before anything else: counts the bytes tuios writes, keeps
// every animation frame time and every long task.
const probe = () => {
  window.perfProbe = { frames: [], long: [], out: 0, writes: 0, rec: false };
  const p = window.perfProbe;
  const tick = (t) => { if (p.rec) p.frames.push(t); requestAnimationFrame(tick); };
  requestAnimationFrame(tick);
  new PerformanceObserver((l) => { for (const e of l.getEntries()) if (p.rec) p.long.push(e.duration); }).observe({ type: 'longtask', buffered: false });
  // The page sets onTuiosReady, and tuios calls it with its API object
  // before the first frame, so the wrapper goes on there.
  let ready;
  Object.defineProperty(window, 'onTuiosReady', {
    configurable: true,
    get: () => ready,
    set: (fn) => {
      ready = (api) => {
        const on = api.onOutput;
        api.onOutput = (cb) => on((b) => { if (p.rec) { p.out += b.length; p.writes++; } cb(b); });
        return fn(api);
      };
    },
  });
};

let browser;
try {
  const launchArgs = ['--mute-audio'];
  if (gpu) launchArgs.push('--enable-gpu', '--ignore-gpu-blocklist', '--use-angle=vulkan', '--enable-features=Vulkan');
  browser = await chromium.launch({ executablePath: process.env.CHROMIUM || undefined, args: launchArgs });
  const context = await browser.newContext({ viewport: { width: 1400, height: 900 }, deviceScaleFactor: Number(flag('dpr') || 1) });
  await context.addInitScript(probe);
  const page = await context.newPage();
  const logs = [];
  page.on('pageerror', (err) => logs.push('pageerror: ' + err.message));
  const cdp = await context.newCDPSession(page);

  await page.goto('http://127.0.0.1:' + port + '/' + (renderer ? '?renderer=' + renderer : ''));
  await page.waitForFunction(() => window.tuiosTimings && window.tuiosTimings.firstFrame, null, { timeout: 90000 });
  const timings = await page.evaluate(() => window.tuiosTimings);
  const env = await page.evaluate(() => {
    const c = document.createElement('canvas').getContext('webgl2');
    const ext = c && c.getExtension('WEBGL_debug_renderer_info');
    return { gl: ext ? c.getParameter(ext.UNMASKED_RENDERER_WEBGL) : null, renderer: window.webterm.renderer, cols: window.webterm.cols, rows: window.webterm.rows, dpr: devicePixelRatio };
  });

  let seen = 0;
  const waitEvent = async (type, match = '() => true', timeout = 20000) => {
    const handle = await page.waitForFunction(({ type, match, from }) => {
      const ok = eval(match);
      const i = window.tuiosEvents.findIndex((e, k) => k >= from && e.type === type && ok(e));
      return i >= 0 ? i : null;
    }, { type, match, from: seen }, { timeout });
    seen = (await handle.jsonValue()) + 1;
  };
  const settle = (ms = 600) => page.waitForTimeout(ms);

  // Profiler samples split by owner: Go (wasm functions), the Go to JS bridge
  // (wasm_exec.js), the terminal (webterm.js: xterm parse and draw calls), the
  // page, the garbage collector, and the rest of the browser's own work.
  await cdp.send('Profiler.enable');
  await cdp.send('Profiler.setSamplingInterval', { interval: 200 });
  const owner = (n) => {
    const url = n.callFrame.url || '';
    const fn = n.callFrame.functionName;
    if (url.startsWith('wasm://') || url.endsWith('.wasm')) return 'go';
    if (url.endsWith('wasm_exec.js')) return 'bridge';
    if (url.endsWith('webterm.js') || url.endsWith('webterm-vtgl.js')) return 'terminal';
    if (fn === '(garbage collector)') return 'gc';
    if (fn === '(idle)') return 'idle';
    if (fn === '(program)') return 'browser';
    if (url.includes('127.0.0.1')) return 'page';
    return 'other';
  };
  // Main thread trace events by name, in ms, so the browser's own share of
  // the work (paint, GPU waits, layout) has names.
  const startTrace = () => {
    const events = [];
    const onData = (d) => events.push(...d.value);
    cdp.on('Tracing.dataCollected', onData);
    const started = cdp.send('Tracing.start', { categories: 'devtools.timeline,disabled-by-default-devtools.timeline,gpu,v8,blink,cc,viz', transferMode: 'ReportEvents' });
    return async () => {
      await started;
      const done = new Promise((r) => cdp.once('Tracing.tracingComplete', r));
      await cdp.send('Tracing.end');
      await done;
      cdp.off('Tracing.dataCollected', onData);
      const main = events.find((e) => e.name === 'thread_name' && e.args?.name === 'CrRendererMain');
      const by = {};
      for (const e of events) {
        if (!main || e.pid !== main.pid || e.tid !== main.tid || e.ph !== 'X' || !e.dur) continue;
        by[e.name] = (by[e.name] || 0) + e.dur / 1000;
      }
      return Object.entries(by).sort((a, b) => b[1] - a[1]).slice(0, 25).map(([k, v]) => [k, Math.round(v)]);
    };
  };
  const scenario = async (name, body) => {
    await settle();
    await page.evaluate(() => { const p = window.perfProbe; p.frames = []; p.long = []; p.out = 0; p.writes = 0; p.rec = true; });
    await cdp.send('Profiler.start');
    const tracing = process.env.PERF_TRACE ? startTrace() : null;
    const t0 = Date.now();
    const extra = await body();
    const wall = Date.now() - t0;
    const { profile } = await cdp.send('Profiler.stop');
    if (tracing) console.error(name, 'trace', JSON.stringify(await tracing()));
    const probeData = await page.evaluate(() => { const p = window.perfProbe; p.rec = false; return { frames: p.frames, long: p.long, out: p.out, writes: p.writes }; });
    const self = {};
    const byId = new Map(profile.nodes.map((n) => [n.id, n]));
    const dts = profile.timeDeltas;
    for (let i = 0; i < profile.samples.length; i++) {
      const o = owner(byId.get(profile.samples[i]));
      self[o] = (self[o] || 0) + (dts[i] || 0) / 1000;
    }
    const iv = [];
    for (let i = 1; i < probeData.frames.length; i++) iv.push(probeData.frames[i] - probeData.frames[i - 1]);
    if (process.env.PERF_TOP) {
      const fnSelf = new Map();
      for (let i = 0; i < profile.samples.length; i++) {
        const n = byId.get(profile.samples[i]);
        const key = n.callFrame.functionName + ' ' + (n.callFrame.url || '').split('/').pop() + ':' + n.callFrame.lineNumber;
        fnSelf.set(key, (fnSelf.get(key) || 0) + (dts[i] || 0) / 1000);
      }
      const parent = new Map();
      for (const n of profile.nodes) for (const c of n.children || []) parent.set(c, n.id);
      const incl = new Map();
      for (let i = 0; i < profile.samples.length; i++) {
        const seen = new Set();
        for (let id = profile.samples[i]; id !== undefined; id = parent.get(id)) {
          const fn = byId.get(id).callFrame.functionName;
          if (!fn || seen.has(fn)) continue;
          seen.add(fn);
          incl.set(fn, (incl.get(fn) || 0) + (dts[i] || 0) / 1000);
        }
      }
      console.error(name, 'incl', JSON.stringify([...incl].filter(([k]) => !k.startsWith('(')).sort((a, b) => b[1] - a[1]).slice(0, 70).map(([k, v]) => [k, Math.round(v)])));
      if (process.env.PERF_CALLERS) {
        const re = new RegExp(process.env.PERF_CALLERS);
        const chains = new Map();
        for (let i = 0; i < profile.samples.length; i++) {
          const chain = [];
          for (let id = profile.samples[i]; id !== undefined && chain.length < 6; id = parent.get(id)) chain.push(byId.get(id).callFrame.functionName);
          const at = chain.findIndex((f) => re.test(f));
          if (at < 0) continue;
          const key = chain.slice(at, at + 5).join(' < ');
          chains.set(key, (chains.get(key) || 0) + (dts[i] || 0) / 1000);
        }
        console.error(name, 'callers', JSON.stringify([...chains].sort((a, b) => b[1] - a[1]).slice(0, 15).map(([k, v]) => [k, Math.round(v)])));
      }
      console.error(name, 'top', JSON.stringify([...fnSelf].sort((a, b) => b[1] - a[1]).slice(0, 25).map(([k, v]) => [k, Math.round(v)])));
    }
    const busy = Object.entries(self).filter(([k]) => k !== 'idle').reduce((a, [, v]) => a + v, 0);
    const frames = Math.max(1, iv.length);
    const r = {
      wallMs: wall,
      frames: iv.length,
      frameMs: { mean: mean(iv), p50: pct(iv, 0.5), p95: pct(iv, 0.95), max: pct(iv, 1) },
      dropped: iv.filter((x) => x > 25).reduce((a, x) => a + Math.round(x / 16.67) - 1, 0),
      longTasks: probeData.long.length,
      longTaskMs: Math.round(probeData.long.reduce((a, b) => a + b, 0)),
      outBytes: probeData.out,
      outWrites: probeData.writes,
      mainBusyMs: Math.round(busy),
      busyPerFrameMs: +(busy / frames).toFixed(2),
      split: Object.fromEntries(Object.entries(self).filter(([k]) => k !== 'idle').map(([k, v]) => [k, +(100 * v / (busy || 1)).toFixed(1)])),
      ...extra,
    };
    console.error(name, JSON.stringify(r));
    return r;
  };

  await page.locator('#terminal').click();
  await page.keyboard.press('n');
  await waitEvent('window.open');
  await page.keyboard.press('i');
  await waitEvent('mode', "(e) => e.data.to === 'terminal'");
  await settle(1000);

  const results = {};

  // Typing: one key at a time, as a lesson's show me types, and the time from
  // the keydown to the first animation frame whose buffer shows the key.
  results.type = await scenario('type', async () => {
    const text = 'echo the quick brown fox jumps over the lazy dog';
    await page.evaluate(() => {
      window.perfKeys = [];
      document.addEventListener('keydown', (e) => { if (e.key.length === 1) window.perfKeys.push({ k: e.key, t: e.timeStamp, shown: null }); }, true);
      const cursorLine = () => {
        const b = window.webterm.xterm.buffer.active;
        return b.getLine(b.baseY + b.cursorY)?.translateToString(true) || '';
      };
      window.perfTyped = '';
      const watch = (t) => {
        const line = cursorLine();
        for (const k of window.perfKeys) {
          if (k.shown === null && line.includes(k.want)) k.shown = t;
        }
        requestAnimationFrame(watch);
      };
      requestAnimationFrame(watch);
      document.addEventListener('keydown', (e) => {
        if (e.key.length !== 1) return;
        window.perfTyped += e.key;
        window.perfKeys[window.perfKeys.length - 1].want = window.perfTyped;
      }, true);
    });
    for (const ch of text) {
      await page.keyboard.press(ch === ' ' ? 'Space' : ch);
      await page.waitForTimeout(70);
    }
    await page.waitForFunction(() => window.perfKeys.every((k) => k.shown !== null), null, { timeout: 10000 }).catch(() => {});
    const keys = await page.evaluate(() => window.perfKeys.map((k) => (k.shown === null ? null : k.shown - k.t)));
    const ok = keys.filter((x) => x !== null);
    await page.keyboard.press('Enter');
    return { keys: keys.length, keyLatencyMs: { p50: pct(ok, 0.5), p95: pct(ok, 0.95), max: pct(ok, 1), missed: keys.length - ok.length } };
  });

  // Flood: forty commands with long output, sent at once, so the pane
  // scrolls as fast as tuios can write.
  results.flood = await scenario('flood', async () => {
    await page.evaluate(() => window.tuios.input('tree\r'.repeat(40)));
    await waitEvent('shell.command', "(e) => true", 30000);
    for (let i = 1; i < 40; i++) await waitEvent('shell.command', "(e) => true", 30000);
    await settle(300);
    return {};
  });

  // Wheel: sixty wheel ticks over the pane, one per frame.
  results.wheel = await scenario('wheel', async () => {
    const box = await page.locator('#terminal').boundingBox();
    await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
    for (let i = 0; i < 30; i++) { await page.mouse.wheel(0, -120); await page.waitForTimeout(16); }
    for (let i = 0; i < 30; i++) { await page.mouse.wheel(0, 120); await page.waitForTimeout(16); }
    await settle(300);
    return {};
  });
  await page.keyboard.press('Escape').catch(() => {});

  // Animation: the rain program redraws the whole pane every tick.
  results.rain = await scenario('rain', async () => {
    await page.evaluate(() => window.tuios.input('cmatrix\r'));
    await page.waitForTimeout(3000);
    await page.evaluate(() => window.tuios.input('q'));
    await settle(300);
    return {};
  });

  // Idle: nothing happens, so nothing should run.
  results.idle = await scenario('idle', async () => { await page.waitForTimeout(2000); return {}; });

  if (logs.length) console.error(logs.join('\n'));
  const report = {
    commit: manifest.commit,
    renderer: env.renderer, gl: env.gl, grid: env.cols + 'x' + env.rows, dpr: env.dpr,
    wasm: manifest.wasm,
    files: { 'webterm.js': fileSize('webterm.js'), 'wasm_exec.js': fileSize('wasm_exec.js') },
    start: timings,
    ...results,
  };
  const json = JSON.stringify(report, null, 2);
  if (outFile) fs.writeFileSync(outFile, json + '\n');
  console.log(json);
  if (budgetFile) {
    // Each key is a dotted path into the report. max is an upper limit, and
    // is the value the report must have.
    const budget = JSON.parse(fs.readFileSync(budgetFile, 'utf8'));
    const over = [];
    for (const [key, rule] of Object.entries(budget)) {
      if (key.startsWith('//')) continue;
      const value = key.split('.').reduce((o, k) => (o == null ? undefined : o[k]), report);
      if ('max' in rule && !(typeof value === 'number' && value <= rule.max)) over.push(key + ' is ' + value + ', over the limit of ' + rule.max);
      if ('is' in rule && value !== rule.is) over.push(key + ' is ' + value + ', not ' + rule.is);
    }
    if (over.length) {
      console.error('perf budget: ' + over.length + ' over\n  ' + over.join('\n  '));
      process.exitCode = 1;
    } else {
      console.error('perf budget: all ' + Object.keys(budget).filter((k) => !k.startsWith('//')).length + ' within');
    }
  }
} finally {
  if (browser) await browser.close();
  server.kill();
}
