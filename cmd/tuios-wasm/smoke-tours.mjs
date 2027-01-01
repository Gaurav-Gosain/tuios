import { readFileSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { createRequire } from 'node:module';
import { pathToFileURL } from 'node:url';
import { setTimeout as delay } from 'node:timers/promises';
import { strict as assert } from 'node:assert';

const { Terminal } = createRequire(import.meta.url)(process.env.XTERM_HEADLESS || '@xterm/headless');
const dir = resolve(process.argv[2] || '.wasm-build/site');
await import(pathToFileURL(join(dir, 'wasm_exec.js')));
const go = new Go();
const term = new Terminal({ allowProposedApi: true, cols: 120, rows: 34 });
globalThis.tuiosInitialSize = [120, 34];
globalThis.requestAnimationFrame = (fn) =>
  setTimeout(() => {
    if (!go.exited) fn(performance.now());
  }, 16);

const events = [];
let api;
globalThis.onTuiosReady = (t) => {
  api = t;
  t.onOutput((data) => term.write(data));
  t.onEvent((e) => events.push(e));
};
const { instance } = await WebAssembly.instantiate(readFileSync(join(dir, 'tuios.wasm')), go.importObject);
const done = go.run(instance);

const screen = () => {
  const b = term.buffer.active;
  return Array.from({ length: term.rows }, (_, i) => b.getLine(i + b.baseY)?.translateToString(true)).join(
    '\n',
  );
};
const wait = async (desc, fn) => {
  const until = performance.now() + 7000;
  while (!fn()) {
    if (performance.now() > until) throw Error(desc + '\n' + screen());
    await delay(25);
  }
  console.log('PASS', desc);
};
const see = (text) => wait(text, () => screen().includes(text));
const keys = async (...list) => {
  for (const key of list) {
    const before = events.length;
    api.input(key);
    await wait('key ' + JSON.stringify(key), () => events.slice(before).some((e) => e.type === 'key'));
  }
};

try {
  await wait('ready', () => events.some((e) => e.type === 'ready'));
  const tracks = JSON.parse(api.lessons()).tracks;
  console.log(
    'Tracks',
    tracks.length,
    'steps',
    tracks.reduce((sum, t) => sum + t.steps.length, 0),
  );
  assert.deepEqual(JSON.parse(readFileSync(join(dir, 'lessons.json'), 'utf8')).tracks, tracks);
  assert(api.commands().includes('tour'));
  const sidebar = () => api.state().overlays.includes('sidebar');
  const initial = sidebar();
  for (const n of [1, 2]) {
    api.command('newWindow');
    await wait('pane ' + n, () => api.state().totalWindows === n);
  }
  assert.deepEqual(
    events.filter((e) => e.type === 'window.open').map((e) => e.state.totalWindows),
    [1, 2],
  );
  api.command('tour', 'sidebar');
  await see('Find the sidebar');
  await keys('\x02', 'b', '\x02', 'b');
  await see('Focus the sidebar');
  await keys('\x02', 'e');
  await see('Move between rows');
  await keys('j', 'j');
  await see('Open a row menu');
  await keys('m');
  await see('Resize the sidebar');
  await keys('<');
  await wait(
    'completed sidebar',
    () => !screen().includes('Resize the sidebar') && !screen().includes('Skip'),
  );
  assert.equal(sidebar(), initial);
  assert.equal(api.state().totalWindows, 2);
  assert(!api.state().overlays.includes('railFocus'));
  api.command('tour', 'tiling');
  await see('Split right');
  await keys('\x02', '|');
  await see('Change the width');
  assert.equal(api.state().totalWindows, 3);
  await keys('\x1b');
  await wait('Esc closes tiling', () => !screen().includes('Change the width'));
  for (const [ids, reason] of [
    [
      ['files', 'sessions', 'manage', 'navigate', 'previews', 'folders', 'transfers'],
      'needs a tuios session',
    ],
    [['agents', 'tasks'], 'needs an agent'],
  ]) {
    for (const id of ids) {
      const before = events.length;
      api.command('tour', id);
      await wait(id + ' ' + reason, () =>
        events.slice(before).some((e) => e.type === 'notification' && e.data.message.includes(reason)),
      );
    }
  }
  api.command('tour', 'sidebar');
  await see('Find the sidebar');
  assert.equal(api.lesson('start', 'basics'), null);
  await wait(
    'lesson replaces tour',
    () => api.lessonState().phase === 'running' && !screen().includes('Find the sidebar'),
  );
  api.command('tour', 'sidebar');
  await keys('n');
  await wait('lesson keeps input', () => api.lessonState().index === 1);
  assert(!screen().includes('Find the sidebar'));
  assert.equal(events.filter((e) => e.type === 'exit').length, 0);
} finally {
  api?.stop();
  await done;
  for (const id of go._scheduledTimeouts.values()) clearTimeout(id);
  term.dispose();
}
process.exit(0);
