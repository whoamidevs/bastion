// Saves or reads what the page of the running app keeps in its storage.
//   node storage.mjs set <key> <value>   |   node storage.mjs get <key>
const [what, key, value] = process.argv.slice(2);
let page;
for (let i = 0; i < 300 && !page; i++) {
  await new Promise((r) => setTimeout(r, 200));
  try {
    page = (await (await fetch('http://127.0.0.1:9222/json')).json()).find((t) => t.type === 'page' && t.url.includes('wails'));
  } catch {
    /* not up yet */
  }
}
if (!page) throw new Error('the window did not open within a minute');
const ws = new WebSocket(page.webSocketDebuggerUrl);
await new Promise((ok, no) => ((ws.onopen = ok), (ws.onerror = no)));
const js = (expression) =>
  new Promise((ok) => {
    ws.onmessage = (m) => ok(JSON.parse(m.data).result.result.value);
    ws.send(JSON.stringify({ id: 1, method: 'Runtime.evaluate', params: { expression, returnByValue: true } }));
  });
for (let i = 0; i < 100 && !(await js(`!!document.querySelector('aside .item')`)); i++) await new Promise((r) => setTimeout(r, 200));
if (what === 'set') await js(`localStorage.setItem(${JSON.stringify(key)}, ${JSON.stringify(value)})`);
console.log(JSON.stringify({ value: await js(`localStorage.getItem(${JSON.stringify(key)})`), servers: await js(`[...document.querySelectorAll('aside .item .title')].map((e) => e.textContent.trim()).join()`) }));
ws.close();
