// Drives the running Bastion window through WebView2's DevTools port, the way
// a person would: opens every tab, a dialog and the settings, and, when a test
// server is given, logs in to it, uses the terminal and the files, reconnects,
// and logs in once more through the built-in Tor. Fails on script errors.
//
//   node drive.mjs <screenshot dir> [first|again|update|updated] [server.json] [start, Unix ms]
import { mkdirSync, readFileSync, readdirSync, writeFileSync } from 'node:fs';
import { execFileSync } from 'node:child_process';
import { createHash, randomBytes } from 'node:crypto';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

const [shots, phase = 'first', serverFile = '', t0 = '0'] = process.argv.slice(2);
const server = serverFile ? JSON.parse(readFileSync(serverFile, 'utf8').replace(/^\uFEFF/, '')) : null;
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

let page;
let seen = 'the port is closed';
for (let i = 0; i < 600 && !page; i++) {
  await sleep(100);
  try {
    const list = await (await fetch('http://127.0.0.1:9222/json')).json();
    seen = JSON.stringify(list.map((t) => [t.type, t.url]));
    page = list.find((t) => t.type === 'page' && t.url.includes('wails'));
  } catch {
    /* not up yet */
  }
}
if (!page) throw new Error('the window did not open within a minute: ' + seen);
const tPort = Date.now();

const ws = new WebSocket(page.webSocketDebuggerUrl);
await new Promise((ok, no) => ((ws.onopen = ok), (ws.onerror = no)));
let seq = 0;
const waiting = new Map();
const errors = [];
ws.onmessage = (m) => {
  const d = JSON.parse(m.data);
  if (d.id) return waiting.get(d.id)?.(d);
  if (d.method === 'Runtime.exceptionThrown') errors.push(d.params.exceptionDetails.exception?.description ?? d.params.exceptionDetails.text);
  if (d.method === 'Runtime.consoleAPICalled' && d.params.type === 'error') errors.push(d.params.args.map((a) => a.value ?? a.description).join(' '));
};
const call = (method, params = {}) =>
  new Promise((ok, no) => {
    const id = ++seq;
    waiting.set(id, (d) => (d.error ? no(new Error(`${method}: ${d.error.message}`)) : ok(d.result)));
    ws.send(JSON.stringify({ id, method, params }));
  });
async function js(expression) {
  const r = await call('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true });
  if (r.exceptionDetails) throw new Error(r.exceptionDetails.exception?.description ?? r.exceptionDetails.text);
  return r.result.value;
}
async function shot(name) {
  const r = await call('Page.captureScreenshot', { format: 'png' });
  writeFileSync(`${shots}/${name}.png`, Buffer.from(r.data, 'base64'));
}
function check(ok, what) {
  if (!ok) throw new Error('FAIL ' + what);
  console.log('ok   ' + what);
}
const note = (s) => console.log('     ' + s);
async function until(what, fn, ms = 30000, step = 250) {
  const end = Date.now() + ms;
  for (;;) {
    const v = await fn();
    if (v) return v;
    if (Date.now() > end) throw new Error('FAIL timed out: ' + what);
    await sleep(step);
  }
}
const q = (s) => JSON.stringify(s);
const A = 'window.go.desktop.App';

// Typing goes through the browser's input pipeline, like a keyboard.
const type = (text) => call('Input.insertText', { text });
async function enter() {
  const k = { key: 'Enter', code: 'Enter', windowsVirtualKeyCode: 13, nativeVirtualKeyCode: 13 };
  await call('Input.dispatchKeyEvent', { type: 'keyDown', text: '\r', ...k });
  await call('Input.dispatchKeyEvent', { type: 'keyUp', ...k });
}
const click = (find) => js(`(() => { const e = ${find}; if (!e) return false; e.click(); return true; })()`);
const button = (scope, text) => `[...document.querySelectorAll(${q(scope + ' button')})].find((b) => b.textContent.includes(${q(text)}))`;
const tabNamed = (text) => `[...document.querySelectorAll('.tab')].find((t) => t.textContent.trim().startsWith(${q(text)}))`;

// Frame pacing: how evenly the window repaints while something happens.
const pacer = `window.__fp = {
  run() { this.d = []; this.on = true; let last = performance.now(); const f = (t) => { if (!this.on) return; this.d.push(t - last); last = t; requestAnimationFrame(f); }; requestAnimationFrame(f); },
  stop() { this.on = false; const d = this.d.slice(1).sort((a, b) => a - b); const p = (x) => Math.round(d[Math.min(d.length - 1, Math.floor(d.length * x))] || 0);
    return { frames: d.length, typical: p(0.5), slow95: p(0.95), worst: Math.round(d[d.length - 1] || 0), over50: d.filter((x) => x > 50).length, over200: d.filter((x) => x > 200).length }; },
}; 1`;
const frames = { start: () => js('window.__fp.run(); 1'), stop: () => js('window.__fp.stop()') };
const perf = [];
function pace(what, f) {
  perf.push({ what, ...f });
  note(`frames, ${what}: ${f.frames} drawn, typical ${f.typical} ms, 95% under ${f.slow95} ms, worst ${f.worst} ms, ${f.over50} over 50 ms, ${f.over200} over 200 ms`);
}

const state = (id) => js(`${A}.Server(${q(id)}).then((s) => ({ state: s.state, error: s.error || '', snap: !!s.snapshot, auth: s.auth_method || '', tor: !!s.uses_tor }))`);
const modal = () => js(`(() => { const m = document.querySelector('.backdrop:not([inert]) .modal'); return m ? { text: m.textContent, secret: !!m.querySelector('input[type=password]'), confirm: !!m.querySelector('pre.body') } : null; })()`);
const openServer = (name) => click(`[...document.querySelectorAll('aside .item')].find((b) => b.querySelector('.title').textContent.trim() === ${q(name)})`);
function clipboard() {
  return execFileSync('powershell.exe', ['-NoProfile', '-Command', '[Console]::OutputEncoding = [Text.Encoding]::UTF8; Get-Clipboard -Raw'], { encoding: 'utf8', maxBuffer: 1 << 28 });
}
async function terminalText() {
  await click(`document.querySelector('.termwrap .tools [title^="Скопировать"]')`);
  await sleep(150);
  return clipboard();
}
const sha = (file) => createHash('sha256').update(readFileSync(file)).digest('hex');

async function basics() {
  check((await js('document.documentElement.dataset.os')) === 'windows', 'the app knows it runs on Windows');
  check((await js(`document.querySelector('h1')?.textContent`)) === 'Demo', 'server list is read');
  await shot('overview');

  const tabs = await js(`[...document.querySelectorAll('.tab')].map((t) => t.textContent)`);
  await frames.start();
  for (const [i, t] of tabs.entries()) {
    await js(`document.querySelectorAll('.tab')[${i}].click()`);
    await sleep(250);
    check(await js(`document.querySelectorAll('.tab')[${i}].classList.contains('active') && document.querySelector('.inner').textContent.trim().length > 0`), `tab «${t}»`);
  }
  pace('switching tabs', await frames.stop());
  await frames.start();
  await js(`document.querySelector('header .actions [title="Изменить"]').click()`);
  await sleep(400);
  check(await js(`!!document.querySelector('.backdrop .modal')`), 'a dialog opens');
  check((await js(`getComputedStyle(document.querySelector('.backdrop')).backdropFilter`)) === 'none', 'no blur behind dialogs');
  await shot('dialog');
  await js(`dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))`);
  await sleep(400);
  pace('opening and closing a dialog', await frames.stop());

  await js(`document.querySelector('aside .foot [title="Настройки"]').click()`);
  await sleep(400);
  await shot('settings');
  await js(`[...document.querySelectorAll('.card.tor button')].find((b) => b.textContent.includes('проверить')).click()`);
  let tor;
  for (let i = 0; i < 400 && !tor; i++) {
    await sleep(1000);
    tor = await js(`document.querySelector('.card.tor .row .ok, .card.tor .row .bad')?.outerHTML`);
  }
  await shot('tor');
  check(tor?.includes('Встроенный Tor подключён'), `built-in Tor: ${tor}`);
  await frames.start();
  await js(`document.querySelector('aside .foot [title="Тема"]').click()`);
  await sleep(400);
  check((await js('document.documentElement.dataset.theme')) === 'light', 'light theme');
  await shot('light');
  // The theme is remembered: leave it as it was.
  await js(`document.querySelector('aside .foot [title="Тема"]').click()`);
  await sleep(400);
  pace('changing the theme twice', await frames.stop());
}

// Logs in with the password, as on a first visit: the server's key is shown
// and the password is asked for, with "remember" ticked.
async function firstLogin() {
  await openServer('Ubuntu');
  const t = Date.now();
  check(await click(button('header', 'Подключить')), 'connecting to Ubuntu');
  const failed = async () => {
    const s = await state('ubuntu');
    if (s.state === 'error') throw new Error('FAIL login: ' + s.error);
  };
  const key = await until('the question about the server key', async () => (await failed(), (await modal())?.confirm ? modal() : null));
  check(server.fingerprints.some((f) => key.text.includes(f)), 'the key shown is the key of that server');
  await click(button('.modal', 'Доверять'));
  await until('the password question', async () => (await failed(), (await modal())?.secret));
  await js(`document.querySelector('.modal input[type=password]').focus()`);
  await type('secret');
  check(await click(`document.querySelector('.modal .check input')`), 'the password can be remembered');
  await shot('srv-password');
  await click(`document.querySelector('.modal button[type=submit]')`);
  await until('login', async () => (await failed(), (await state('ubuntu')).state === 'online'));
  note(`logged in ${((Date.now() - t) / 1000).toFixed(1)} s after the click, questions included`);
  await until('the first data from the server', async () => (await state('ubuntu')).snap, 60000);
  check((await state('ubuntu')).auth === 'password', 'logged in with the password');
  await sleep(1500);
  await shot('srv-overview');
}

async function serverTabs() {
  const tabs = await js(`[...document.querySelectorAll('.tab')].map((t) => t.textContent.trim())`);
  await frames.start();
  for (const [i, t] of tabs.entries()) {
    await js(`document.querySelectorAll('.tab')[${i}].click()`);
    await sleep(600);
    // Tabs ask the server when opened: wait for the answer, not for a clock.
    await until(`tab «${t}» to load`, () => js(`!document.querySelector('.inner .spinner')`), 90000).catch(() => note(`tab «${t}» is still loading after 90 s`));
    await sleep(300);
    await shot(`srv-${String(i).padStart(2, '0')}`);
    check(await js(`document.querySelector('.inner').textContent.trim().length > 0`), `on the server: tab «${t}»`);
    const bad = await js(`[...document.querySelectorAll('.inner .bad, .inner .errbox')].map((e) => e.textContent.trim().replace(/\\s+/g, ' ').slice(0, 160)).filter(Boolean).slice(0, 4)`);
    for (const b of bad) note(`  red text: ${b}`);
  }
  pace('walking through the tabs of a connected server', await frames.stop());
}

async function terminal() {
  await click(tabNamed('Терминал'));
  await until('the terminal', () => js(`!!document.querySelector('.termwrap .xterm-helper-textarea')`));
  await sleep(2000);
  note(`terminal drawing: ${await js(`document.querySelector('.termwrap .xterm-screen canvas') ? 'canvas' : 'plain page elements'`)}`);
  const focus = () => js(`document.querySelector('.termwrap .xterm-helper-textarea').focus()`);
  await focus();
  await type('echo bastion-$((6*7)) привет-мир');
  await enter();
  const said = await until('the command to answer', async () => ((await terminalText()).includes('bastion-42') ? terminalText() : null), 20000, 500);
  check(said.includes('bastion-42'), 'a typed command runs and its answer is shown');
  check(said.split('привет-мир').length >= 3, 'Russian text is typed and shown correctly');
  check(true, 'copying from the terminal reaches the Windows clipboard');
  await shot('srv-terminal');

  // A flood of output: 300,000 lines, about 2 MB.
  await focus();
  await frames.start();
  const t = Date.now();
  await type('seq 1 300000; echo done-$((7*7))');
  await enter();
  await until('the flood to end', async () => (await terminalText()).includes('done-49'), 120000, 300);
  const took = (Date.now() - t) / 1000;
  const f = await frames.stop();
  check(took < 60, `300,000 lines of output pass in ${took.toFixed(1)} s`);
  pace('terminal under a flood of output', f);
  const tail = (await terminalText()).trimEnd().split(/\r?\n/).slice(-3).join(' | ');
  check(tail.includes('300000') && tail.includes('done-49'), `the end of the flood is in order: ${tail}`);
  await shot('srv-terminal-flood');
}

async function files() {
  await click(tabNamed('Файлы'));
  await until('the file list', () => js(`!!document.querySelector('tr.frow') || !!document.querySelector('.crumbs')`));
  const dir = join(tmpdir(), 'Проба файлов ' + Date.now());
  mkdirSync(dir);
  const MB = 48;
  const local = join(dir, 'Тест файл.bin');
  writeFileSync(local, randomBytes(MB << 20));
  let t = Date.now();
  const remote = await js(`${A}.UploadFile('ubuntu', '/root', ${q(local)})`);
  const up = (Date.now() - t) / 1000;
  check(remote === '/root/Тест файл.bin', `a file with a Russian name and a space is uploaded (${MB} MB, ${(MB / up).toFixed(0)} MB/s)`);
  const listed = await js(`${A}.ListDir('ubuntu', '/root').then((l) => l.entries.find((e) => e.name === 'Тест файл.bin')?.size)`);
  check(listed === MB << 20, 'the server lists it with the right size');
  const copy = join(dir, 'копия.bin');
  t = Date.now();
  await js(`${A}.DownloadFile('ubuntu', ${q(remote)}, ${q(copy)})`);
  check(sha(copy) === sha(local), `downloaded back, byte for byte the same (${(MB / ((Date.now() - t) / 1000)).toFixed(0)} MB/s)`);

  const text = 'первая строка\nвторая строка\n';
  await js(`${A}.WriteFile('ubuntu', '/root/заметка.txt', ${q(text)})`);
  check((await js(`${A}.ReadFile('ubuntu', '/root/заметка.txt').then((f) => f.text)`)) === text, 'a text file is saved and read back unchanged');

  // Names Windows cannot hold must not stop a download.
  await js(`${A}.MakeDir('ubuntu', '/root/пример')`);
  await js(`${A}.WriteFile('ubuntu', '/root/пример/a:b?.txt', 'x')`);
  await js(`${A}.WriteFile('ubuntu', '/root/пример/CON', 'x')`);
  const into = join(dir, 'папка');
  mkdirSync(into);
  await js(`${A}.DownloadPaths('ubuntu', ['/root/пример'], ${q(into)})`);
  const got = readdirSync(into, { recursive: true }).map(String);
  check(got.length === 3 && !got.some((n) => /[:?]/.test(n.replace(/^.*[\\/]/, ''))), `a folder with names Windows forbids is downloaded as: ${got.join(', ')}`);

  // What the person sees: the list, refreshed.
  await click(tabNamed('Обзор'));
  await sleep(300);
  await click(tabNamed('Файлы'));
  await until('the uploaded file in the list', () => js(`[...document.querySelectorAll('tr.frow')].some((r) => r.textContent.includes('Тест файл.bin'))`), 20000);
  check(true, 'the uploaded file is in the list on screen');
  await shot('srv-files');
}

// Disconnect and connect again: nothing may be asked this time.
async function reconnect(why) {
  await openServer('Ubuntu');
  if ((await state('ubuntu')).state === 'online') {
    await click(button('header', 'Отключить'));
    await until('disconnecting', async () => (await state('ubuntu')).state !== 'online');
  }
  const t = Date.now();
  await click(button('header', 'Подключить'));
  await until('login without questions', async () => {
    if (await modal()) throw new Error(`FAIL ${why}: Bastion asks again: ${(await modal()).text.slice(0, 120)}`);
    const s = await state('ubuntu');
    if (s.state === 'error') throw new Error(`FAIL ${why}: ${s.error}`);
    return s.state === 'online';
  });
  check(true, `${why}: logged in without any question in ${((Date.now() - t) / 1000).toFixed(1)} s`);
  await until('data from the server', async () => (await state('ubuntu')).snap, 60000);
}

// The same server through the Tor that Bastion carries, by its onion address
// and with a key file.
async function throughTor() {
  await openServer('Onion');
  const t = Date.now();
  let asked = false;
  for (let attempt = 1; ; attempt++) {
    await click(button('header', 'Подключить'));
    const r = await until(
      'the onion address to answer',
      async () => {
        const m = await modal();
        if (m?.confirm && !asked) {
          check(server.fingerprints.some((f) => m.text.includes(f)), 'through Tor: the key shown is the key of that server');
          await click(button('.modal', 'Доверять'));
          asked = true;
        }
        const s = await state('onion');
        return s.state === 'online' || s.state === 'error' ? s : null;
      },
      300000,
      500,
    );
    if (r.state === 'online') break;
    note(`attempt ${attempt} through Tor: ${r.error.split('\n')[0]}`);
    if (attempt === 4) throw new Error('FAIL through Tor: ' + r.error);
    await sleep(20000); // a new onion address takes a few minutes to become known
  }
  const s = await state('onion');
  check(s.tor && s.auth === 'key', `through the built-in Tor: logged in with a key file in ${((Date.now() - t) / 1000).toFixed(0)} s`);
  await until('data through Tor', async () => (await state('onion')).snap, 120000);
  const there = await js(`${A}.ListDir('onion', '/root').then((l) => l.entries.some((e) => e.name === 'Тест файл.bin'))`);
  check(there, 'through Tor: it is the same server, the uploaded file is there');
  // The panel fills in steps; the three relays of the chain come last.
  const panel = () => js(`${A}.Server('onion').then((s) => s.route_info ? { kind: s.route_info.kind, leak: !!s.route_info.leak, relays: (s.route_info.circuit || []).length, note: s.route_info.circuit_note || '' } : null)`);
  await until('the chain of Tor relays', async () => { const p = await panel(); return p && (p.relays || p.note); }, 90000, 1000).catch(() => {});
  const route = await panel();
  check(route && route.kind === 'tor' && !route.leak, `through Tor: the route panel reports no leak of the real address and shows ${route?.relays} relays${route?.note ? ' (' + route.note + ')' : ''}`);
  await sleep(1500);
  await shot('srv-onion');
  await click(button('header', 'Отключить'));
  await until('disconnecting', async () => (await state('onion')).state !== 'online');
}

// A newer version is out (feed.mjs): the person puts it off, then takes it.
const offer = () => until('the offer to update', async () => ((await modal())?.text.includes('Вышла новая версия') ? modal() : null), 60000);
async function update() {
  const m = await offer();
  check(m.text.includes('99.0.0') && m.text.includes('Первое изменение'), 'a newer version is offered at the start, with what is new in it');
  check(!m.text.includes('**') && !m.text.includes('быть не должно'), 'the release text is shown clean');
  await shot('update-offer');
  await click(button('.modal', 'Позже'));
  await until('the dialog to close', async () => !(await modal()));
  check(await js(`!!document.querySelector('aside .update')`), '«Позже» closes it and leaves a reminder in the sidebar');
  await shot('update-later');
  await click(`document.querySelector('aside .update')`);
  await offer();
  check(await click(button('.modal', 'Обновить')), 'the update is started');
}

try {
  await call('Runtime.enable');
  await call('Page.enable');
  await until('the window to draw', () => js(`!!document.querySelector('.tab')`), 20000, 50);
  if (Number(t0)) {
    const nav = await js(`(() => { const n = performance.getEntriesByType('navigation')[0]; return { script: Math.round(n.domInteractive), origin: Math.round(performance.timeOrigin) }; })()`);
    note(`start: the window is ready ${((Date.now() - Number(t0)) / 1000).toFixed(1)} s after the launch; the page began loading at ${((nav.origin - Number(t0)) / 1000).toFixed(1)} s and its script ran ${nav.script} ms later`);
  }
  await js(pacer);
  note(await js('navigator.userAgent'));
  if (phase === 'first') {
    await basics();
    if (server) {
      note(`test server: ${server.release}`);
      await firstLogin();
      await serverTabs();
      await terminal();
      await files();
      await reconnect('the password was remembered');
      await throughTor();
    }
  } else if (phase === 'update') {
    await update();
  } else if (phase === 'updated') {
    await offer(); // the stand-in release is always newer
    check(true, 'the updated app works');
  } else {
    await reconnect('after an update and a restart');
  }
  check(errors.length === 0, 'no script errors' + errors.map((e) => '\n  ' + e).join(''));
  writeFileSync(`${shots}/perf-${phase}.json`, JSON.stringify(perf, null, 1));
  ws.close();
  process.exit(0);
} catch (e) {
  console.log(String(e.message ?? e));
  for (const x of errors) console.log('  script error: ' + x);
  await shot('failure').catch(() => {});
  process.exit(1);
}
