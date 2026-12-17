// Drives the running Bastion window through WebView2's DevTools port: opens
// every tab, a dialog and a toast, and fails on script errors.
import { writeFileSync } from 'node:fs';

const shots = process.argv[2];
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

let page;
let seen = 'the port is closed';
for (let i = 0; i < 120 && !page; i++) {
  await sleep(500);
  try {
    const list = await (await fetch('http://127.0.0.1:9222/json')).json();
    seen = JSON.stringify(list.map((t) => [t.type, t.url]));
    page = list.find((t) => t.type === 'page' && t.url.includes('wails'));
  } catch {
    /* not up yet */
  }
}
if (!page) throw new Error('the window did not open within a minute: ' + seen);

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

await call('Runtime.enable');
await call('Page.enable');
for (let i = 0; i < 40 && !(await js(`!!document.querySelector('.tab')`)); i++) await sleep(250);
console.log('     ' + (await js('navigator.userAgent')));
check((await js('document.documentElement.dataset.os')) === 'windows', 'the app knows it runs on Windows');
check((await js(`document.querySelector('h1')?.textContent`)) === 'Demo', 'server list is read');
await shot('overview');

const tabs = await js(`[...document.querySelectorAll('.tab')].map((t) => t.textContent)`);
for (const [i, t] of tabs.entries()) {
  await js(`document.querySelectorAll('.tab')[${i}].click()`);
  await sleep(250);
  check(await js(`document.querySelectorAll('.tab')[${i}].classList.contains('active') && document.querySelector('.inner').textContent.trim().length > 0`), `tab «${t}»`);
}
await js(`document.querySelector('header .actions [title="Изменить"]').click()`);
await sleep(400);
check(await js(`!!document.querySelector('.backdrop .modal')`), 'a dialog opens');
check((await js(`getComputedStyle(document.querySelector('.backdrop')).backdropFilter`)) === 'none', 'no blur behind dialogs');
await shot('dialog');
await js(`dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))`);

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
await js(`document.querySelector('aside .foot [title="Тема"]').click()`);
await sleep(400);
check((await js('document.documentElement.dataset.theme')) === 'light', 'light theme');
await shot('light');

check(errors.length === 0, 'no script errors' + errors.map((e) => '\n  ' + e).join(''));
// The theme is remembered: leave it as it was.
await js(`document.querySelector('aside .foot [title="Тема"]').click()`);
ws.close();
process.exit(0);
