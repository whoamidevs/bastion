// Manages a real Coolify through Bastion's Coolify tab, clicking and typing in
// the page. Every request the tab sends is watched: one Coolify refuses is a
// failure, unless the step expects it.
//
//   node drive.mjs <screenshot dir>
import { writeFileSync } from 'node:fs';
import { execFileSync } from 'node:child_process';

const [shots] = process.argv.slice(2);
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
let page;
for (let i = 0; i < 240 && !page; i++) {
  await sleep(500);
  page = await fetch('http://127.0.0.1:9222/json').then((r) => r.json()).then((l) => l.find((t) => t.type === 'page' && t.url.includes('34116'))).catch(() => null);
}
if (!page) throw new Error('the page did not open');
const ws = new WebSocket(page.webSocketDebuggerUrl);
await new Promise((ok, no) => ((ws.onopen = ok), (ws.onerror = no)));
let seq = 0;
const waiting = new Map();
const scriptErrors = [];
ws.onmessage = (m) => {
  const d = JSON.parse(m.data);
  if (d.id) return waiting.get(d.id)?.(d);
  if (d.method === 'Runtime.exceptionThrown') scriptErrors.push(d.params.exceptionDetails.exception?.description ?? d.params.exceptionDetails.text);
};
const call = (method, params = {}) => new Promise((ok, no) => {
  const id = ++seq;
  waiting.set(id, (d) => (d.error ? no(new Error(d.error.message)) : ok(d.result)));
  ws.send(JSON.stringify({ id, method, params }));
});
async function js(expression) {
  const r = await call('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true });
  if (r.exceptionDetails) throw new Error(r.exceptionDetails.exception?.description ?? r.exceptionDetails.text);
  return r.result.value;
}
await call('Runtime.enable');
await call('Page.enable');
async function shot(name) {
  const r = await call('Page.captureScreenshot', { format: 'png' });
  writeFileSync(`${shots}/${name}.png`, Buffer.from(r.data, 'base64'));
}
async function until(what, fn, ms = 60000, step = 1000) {
  const end = Date.now() + ms;
  for (;;) {
    const v = await fn();
    if (v) return v;
    if (Date.now() > end) throw new Error('timed out: ' + what);
    await sleep(step);
  }
}

// What a person does, in the page: press a button by its text or tooltip,
// fill a field by its label, open a section, a tab, a row.
const helpers = `
window.sl = (ms) => new Promise((r) => setTimeout(r, ms));
window.vis = (s, root = document) => [...root.querySelectorAll(s)].filter((e) => e.checkVisibility());
window.type = async (ph, v) => { const i = vis('main input').find((i) => i.placeholder === ph); if (!i) throw new Error('no field with «' + ph + '»'); Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set.call(i, v); i.dispatchEvent(new Event('input', { bubbles: true })); await sl(100); };
window.reqs = []; window.pending = 0; window.stamps = [];
// Coolify takes 200 requests a minute; a person does not click that fast.
window.pace = async () => { for (;;) { const now = Date.now(); window.stamps = window.stamps.filter((t) => now - t < 62000); if (window.stamps.length < 130) return; await sl(1000); } };
if (!window.__wrapped) {
  window.__wrapped = true;
  const app = window.go.desktop.App, was = app.CoolifyCall;
  const whole = app.Coolify;
  app.Coolify = async (id) => { for (let i = 0; i < 5; i++) window.stamps.push(Date.now()); return whole(id); };
  app.CoolifyCall = async (id, m, p, b) => {
    window.pending++; window.stamps.push(Date.now());
    try { const r = await was(id, m, p, b); window.reqs.push({ m, p, at: Date.now(), code: r.code, err: r.code >= 200 && r.code < 300 ? '' : r.body.slice(0, 600), sent: r.code >= 400 ? b.slice(0, 600) : '' }); return r; }
    catch (e) { window.reqs.push({ m, p, code: -1, err: String(e), sent: '' }); throw e; }
    finally { window.pending--; }
  };
}
window.idle = async () => { await sl(250); for (let i = 0; i < 240 && window.pending; i++) await sl(250); await sl(200); };
window.press = async (t, scope = 'main') => { const b = vis(scope + ' button').filter((b) => b.textContent.trim() === t || b.title === t).pop(); if (!b) throw new Error('no button «' + t + '» in: ' + vis(scope + ' button').map((b) => b.textContent.trim() || b.title).join(', ').slice(-700)); if (b.disabled) throw new Error('button «' + t + '» is off: ' + document.querySelector('main').innerText.slice(-300)); b.click(); await idle(); };
window.nav = async (t, n = 0) => { const el = vis('nav.cf-subnav').at(n); const b = el && [...el.querySelectorAll('button')].find((b) => b.textContent.trim() === t); if (!b) throw new Error('no tab «' + t + '»'); b.click(); await idle(); };
window.fill = async (label, val) => { const l = vis('main label').find((x) => (x.querySelector('.lbl') ?? x.querySelector('span') ?? x).textContent.replace(/\\s*\\*$/, '').trim() === label); if (!l) throw new Error('no field «' + label + '»'); const i = l.querySelector('input,textarea,select');
  if (i.type === 'checkbox') { if (i.checked !== val) i.click(); return sl(80); }
  if (i.tagName === 'SELECT') { const o = [...i.options].find((o) => o.value === val || o.textContent.trim() === val); if (!o) throw new Error('«' + label + '» has no ' + val + ': ' + [...i.options].map((o) => o.textContent)); i.value = o.value; }
  else Object.getOwnPropertyDescriptor((i.tagName === 'TEXTAREA' ? HTMLTextAreaElement : HTMLInputElement).prototype, 'value').set.call(i, val);
  i.dispatchEvent(new Event('input', { bubbles: true })); i.dispatchEvent(new Event('change', { bubbles: true })); await sl(80); };
window.row = async (name) => { const b = vis('main button.open').find((b) => b.textContent.trim() === name); if (!b) throw new Error('no «' + name + '» in the list: ' + vis('main button.open').map((b) => b.textContent.trim())); b.click(); await idle(); };
window.yes = async () => { const b = vis('main .cf-confirm button, main .confirm button').filter((b) => /danger|primary/.test(b.className)).pop(); if (!b) throw new Error('nothing to confirm'); b.click(); await idle(); };
window.api1 = async (m, p, b) => { const r = await window.go.desktop.App.CoolifyCall('cooltest', m, p, b ? JSON.stringify(b) : ''); try { return JSON.parse(r.body); } catch { return r.body; } };
1`;
await until('the app', () => js(`!!window.go?.desktop?.App && !!document.querySelector('h1')`));
await js(helpers);

const failed = [];
let count = 0;
/** One step; its code runs in the page. expect: a refusal that is right. */
async function step(name, code, { expect = null, ms = 180000 } = {}) {
  await js('window.pace()');
  const from = await js('window.reqs.length');
  let err = '';
  let out;
  try {
    out = await Promise.race([js(`(async () => { ${code} })()`), sleep(ms).then(() => { throw new Error('the step took too long'); })]);
  } catch (e) {
    err = e.message.split('\n    at ')[0];
  }
  const bad = (await js(`window.reqs.slice(${from})`)).filter((r) => (r.code < 200 || r.code >= 300) && !(expect && expect.test(`${r.code} ${r.m} ${r.p} ${r.err}`)));
  for (const r of bad) err += `\n       ${r.m} ${r.p} -> ${r.code} ${r.err}${r.sent && !/password|secret|private_key|token/i.test(r.sent) ? '\n       sent ' + r.sent : ''}`;
  count++;
  if (err) {
    failed.push(name);
    console.log('FAIL ' + name + ': ' + err);
    await shot('fail-' + failed.length).catch(() => {});
    await js(`(async () => { for (const b of vis('main button').filter((b) => b.textContent.trim() === 'Отмена' || b.title === 'Закрыть')) b.click(); await sl(200); })()`).catch(() => {});
  } else console.log('ok   ' + name + (out === undefined ? '' : ': ' + String(out).slice(0, 300)));
  return !err;
}
const home = `if (vis('main button').some((b) => b.textContent.trim() === 'к списку')) await press('к списку');`;
const section = (s) => `${home} await nav(${JSON.stringify(s)});`;
const open = (name) => `${section('Приложения и сервисы')} await press('обновить'); await row(${JSON.stringify(name)});`;
const create = (what, fields) => `${home} await press('создать'); vis('main .what').find((e) => e.textContent.includes(${JSON.stringify(what)})).querySelector('input').click(); await idle();
  ${fields.map(([k, v]) => `await fill(${JSON.stringify(k)}, ${JSON.stringify(v)});`).join(' ')} await press('Создать');`;

// Log in and get a token, all in the window.
await js(`(async () => { [...document.querySelectorAll('button')].find((b) => b.textContent.trim() === 'Подключить').click(); })()`);
await until('the host key question', () => js(`(() => { const b = [...document.querySelectorAll('button')].find((b) => b.textContent.trim() === 'Доверять и запомнить'); b?.click(); return !!b; })()`));
await until('the Coolify tab', () => js(`(() => { const b = [...document.querySelectorAll('.tab')].find((b) => b.textContent.trim() === 'Coolify'); b?.click(); return !!b; })()`));
await until('the token button', () => js(`(() => { const b = [...document.querySelectorAll('main button')].find((b) => b.textContent.trim() === 'Создать токен автоматически'); b?.click(); return !!b; })()`));
await until('Coolify answers', () => js(`!!document.querySelector('nav.cf-subnav')`), 120000);
await shot('start');
console.log('ok   token made, ' + (await js(`document.querySelector('.head p').innerText`)));

await step('first project', `if ((await api1('GET', '/projects')).length) return 'there is one'; await press('создать'); await type('Название проекта', 'Проверка'); await press('Создать проект'); if (!vis('main .what').length) throw new Error('no form'); await press('Закрыть');`);
await step('environments', `await nav('Проекты'); vis('main button').find((b) => b.textContent.trim() === 'Проверка' || b.textContent.includes('Проверка'))?.click(); await idle(); await type('новое окружение', 'staging'); vis('main input').find((i) => i.placeholder === 'новое окружение').dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true })); await idle(); const p = (await api1('GET', '/projects'))[0]; const e = await api1('GET', '/projects/' + p.uuid + '/environments'); if (!e.some((x) => x.name === 'staging')) throw new Error('no staging: ' + JSON.stringify(e).slice(0, 200));`);
await step('server is made ready', `await nav('Серверы'); await row('localhost'); await press('поставить недостающее'); await yes();
  for (let i = 0; i < 40; i++) { const s = await api1('GET', '/servers'); if (s[0]?.settings?.is_usable) return 'usable'; await sl(4000); } throw new Error('not usable: ' + JSON.stringify((await api1('GET', '/servers'))[0]?.settings).slice(0, 500));`, { ms: 240000 });
await step('server settings', `await nav('Настройки', 1); await fill('Описание', 'проверка'); await fill('Сборок одновременно', '3'); await fill('Предупреждать, когда диск занят на, %', '85'); await fill('Часовой пояс', 'Europe/Moscow'); await press('Сохранить');`);
await step('server check', `await press('проверить связь');`);
await step('proxy settings', `await nav('Прокси', 1); await fill('Или переводить с них на', 'https://example.com'); await press('Сохранить');`);
await step('proxy file', `document.querySelector('main details summary')?.click(); await sl(200); const t = document.querySelector('main details textarea'); if (!t || !t.value.includes('services')) throw new Error('no file: ' + t?.value?.slice(0, 200)); Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value').set.call(t, t.value.trimEnd() + '\\n# bastion\\n'); t.dispatchEvent(new Event('input', { bubbles: true })); await sl(100); await press('Сохранить', 'main details'); const p = await api1('GET', '/servers/' + (await api1('GET', '/servers'))[0].uuid + '/proxy'); if (!String(p.configuration).includes('# bastion')) throw new Error('the file did not change');`);
await step('proxy restart', `await press('перезапустить прокси'); await yes();`);
await step('docker cleanup', `await nav('Очистка Docker', 1); await fill('Чистить, когда диск занят на, %', '75'); await press('Сохранить'); await press('очистить сейчас'); await yes();`);
await step('network', `await nav('Сети', 1); await press('сеть'); await fill('Название', 'inner'); await fill('Имя сети Docker', 'bastion-inner'); await press('Добавить'); if (!document.querySelector('main').innerText.includes('bastion-inner')) throw new Error('not in the list');`);
await step('registries', `await nav('Реестры образов', 1); if (!document.querySelector('main .card').innerText.length) throw new Error('empty');`);
await step('registry login is refused with a wrong password', `await press('войти в реестр'); await fill('Реестр', 'ghcr.io'); await fill('Логин', 'nobody'); await fill('Пароль или токен', 'wrong'); await press('Добавить'); await press('Отмена');`, { expect: /^4\d\d POST \/servers\/[^/]+\/registries/ });
await step('sentinel', `await nav('Наблюдение', 1); await fill('Хранить замеры, дней', '5'); await press('Сохранить');`);
await step('log drains', `await nav('Отправка логов', 1);`);
await step('cloudflare', `await nav('Cloudflare Tunnel', 1);`);
await step('server variables', `await nav('Общие переменные', 1); await press('переменная'); await fill('Имя', 'SRV_A'); await fill('Значение', '1'); await press('Добавить'); await press('Изменить', 'main .card'); await fill('Значение', '2'); await press('Сохранить'); await press('Удалить', 'main .card'); await yes();`);
await step('this server cannot be removed', `await nav('Удаление', 1); if (!document.querySelector('main .card').innerText.includes('убрать его нельзя')) throw new Error(document.querySelector('main .card').innerText);`);
await shot('server');

await step('ssh key is made', `${section('Ключи и репозитории')} await press('создать ключ'); await type('Название ключа', 'bastion-key'); await press('Создать'); await sl(4000); await idle(); const line = document.querySelector('main code.pub')?.textContent ?? ''; if (!line.startsWith('ssh-ed25519 ')) throw new Error('no public half'); const k = (await api1('GET', '/security/keys')).find((k) => k.name === 'bastion-key'); if (!k) throw new Error('not in Coolify'); if (k.public_key && k.public_key.split(' ')[1] !== line.split(' ')[1]) throw new Error('halves differ');`);
await step('ssh key is renamed and removed', `const r = vis('main tr').find((r) => r.innerText.includes('bastion-key')); [...r.querySelectorAll('button')].find((b) => b.title === 'Изменить').click(); await sl(200); await fill('Название', 'bastion-key-2'); await press('Сохранить'); const r2 = vis('main tr').find((r) => r.innerText.includes('bastion-key-2')); [...r2.querySelectorAll('button')].find((b) => b.title === 'Удалить').click(); await sl(200); await yes(); if (document.querySelector('main table')?.innerText.includes('bastion-key-2')) throw new Error('still there');`);
await step('github and gitlab lists', `await nav('GitHub', 1); await nav('GitLab', 1); await press('подключить GitLab'); await fill('Название', 'lab'); await press('Добавить'); const r = vis('main tr').find((r) => r.innerText.includes('lab') && r.querySelector('button[title="Удалить"]')); r.querySelector('button[title="Удалить"]').click(); await sl(200); await yes();`);
await step('backup storage', `${section('Хранилища копий')} await press('хранилище'); await fill('Название', 'box'); await fill('Адрес', 'https://example.com'); await fill('Бакет', 'backups'); await fill('Ключ доступа', 'key'); await fill('Секретный ключ', 'nothing'); await press('Добавить'); await press('Изменить', 'main .card'); await fill('Регион', 'eu-1'); await press('Сохранить');`);
await step('a dead storage is reported', `await press('проверить', 'main .card');`, { expect: /validate/ });
await step('storage is removed', `await press('Удалить', 'main .card'); await yes();`);
await step('shared variables', `${section('Общие переменные')} for (const s of ['везде', 'в проекте', 'в окружении проекта', 'на сервере']) { const e = vis('main select[aria-label="Где действуют"]')[0]; e.value = [...e.options].find((o) => o.textContent === s).value; e.dispatchEvent(new Event('change', { bubbles: true })); await idle(); await idle(); if (!vis('main button').some((b) => b.textContent.trim() === 'переменная')) return 'no projects yet, only ' + s; await press('переменная'); await fill('Имя', 'SHARED_A'); await fill('Значение', '1'); await press('Добавить'); await press('Удалить', 'main .card'); await yes(); }`);
for (const [ch, fields] of [['Telegram', [['Токен бота', '1:abc'], ['Номер чата', '42'], ['Деплой прошёл', true]]], ['Почта', [['Почтовый сервер', 'example.com'], ['Порт', '2525'], ['Кому', 'a@example.com'], ['От кого: адрес', 'b@example.com']]], ['Discord', [['Адрес вебхука', 'https://discord.com/api/webhooks/1/a']]], ['Slack', [['Адрес вебхука', 'https://hooks.slack.com/services/a/b/c']]], ['Pushover', [['Ключ пользователя', 'u'], ['Токен приложения', 't']]], ['Свой адрес', [['Адрес', 'https://example.com/hook']]]])
  await step('notifications: ' + ch, `${section('Уведомления')} await nav(${JSON.stringify(ch)}, 1); ${fields.map(([k, v]) => `await fill(${JSON.stringify(k)}, ${JSON.stringify(v)});`).join(' ')} await press('Сохранить');`);
await step('team', `${section('Команда и журнал')} if (!document.querySelector('main table')) throw new Error('no events'); await nav('Метки', 1); await press('метка'); await fill('Название', 'prod'); await press('Добавить'); await nav('Участники', 1); if (!document.querySelector('main').innerText.includes('tester@example.com')) throw new Error('no member');`);
await shot('team');


const status = (kind, name, want, ms) => `for (let i = 0; i < ${ms / 3000}; i++) { const r = (await api1('GET', '/${kind}')).find((x) => x.name === ${JSON.stringify(name)}); window.last = r?.status; if (${want}.test(r?.status ?? '')) return r.status; await sl(3000); } throw new Error('status is ' + window.last);`;
await step('catalog', `${home} await press('создать'); vis('main .what').find((e) => e.textContent.includes('каталога')).querySelector('input').click(); for (let i = 0; i < 40 && !document.querySelector('.catalog'); i++) await sl(500); const n = document.querySelectorAll('.catalog .tpl').length; if (n < 50) throw new Error('only ' + n + ' services: ' + document.querySelector('main').innerText.slice(-300)); await press('Отмена'); return n + ' shown, ' + (document.querySelector('main').innerText.match(/из (\\d{2,})/)?.[1] ?? n) + ' in all';`);
await step('create: postgres', create('База данных', [['Какая', 'postgresql'], ['Название', 'mainpg']]));
await step('create: app from an image', create('Docker-образа', [['Образ', 'nginx'], ['Тег', 'alpine'], ['Порт приложения', '80'], ['Название', 'web']]));
await step('create: app from a Dockerfile', create('из Dockerfile', [['Текст Dockerfile', 'FROM nginx:alpine\nRUN echo hello > /usr/share/nginx/html/index.html'], ['Порт приложения', '80'], ['Название', 'inline'], ['Сразу запустить', false]]));
await step('create: app from git', create('открытого git', [['Адрес репозитория', 'https://github.com/coollabsio/coolify-examples'], ['Ветка', 'main'], ['Способ сборки', 'static'], ['Порт приложения', '80'], ['Название', 'gitapp'], ['Сразу запустить', false]]));
await step('create: compose service', create('файла Docker Compose', [['Файл Docker Compose', 'services:\n  web:\n    image: nginx:alpine\n'], ['Название', 'stack']]));
await step('create: sqlite', create('База данных', [['Какая', 'sqlite'], ['Название', 'lite'], ['Сразу запустить', false]]));
await step('create: from the catalog', `${home} await press('создать'); vis('main .what').find((e) => e.textContent.includes('каталога')).querySelector('input').click(); for (let i = 0; i < 40 && !document.querySelector('.catalog'); i++) await sl(500); await fill('Название в каталоге Coolify', 'uptime-kuma'); await fill('Название', 'kuma'); await fill('Сразу запустить', false); await press('Создать');`);
await step('postgres is running', status('databases', 'mainpg', '/^running/', 240000), { ms: 250000 });
await step('the image app is running', status('applications', 'web', '/^running/', 240000), { ms: 250000 });
await step('the compose service is running', status('services', 'stack', '/^running/', 180000), { ms: 190000 });

await step('list', `${section('Приложения и сервисы')} await press('обновить');`);
await shot('list');
await step('app settings', `${open('web')} await fill('Описание', 'сайт'); await fill('Адреса сайта', 'http://web.example.com'); await fill('Адрес с www', 'www'); await fill('Память', '256m'); await fill('Процессор, ядер', '0.5'); await fill('Проверять', true); await fill('Сжимать ответы', false); await fill('Сколько прежних версий хранить', '3'); for (const d of vis('main details')) d.open = true; await sl(100); await fill('Ждать при остановке, секунд', '20'); await fill('Спрашивать пароль на сайте', true); await fill('Имя', 'u'); await fill('Пароль', 'p12345678'); await press('Сохранить'); const a = (await api1('GET', '/applications')).find((x) => x.name === 'web'); if (a.fqdn !== 'http://web.example.com' || a.limits_memory !== '256m') throw new Error('kept ' + a.fqdn + ' ' + a.limits_memory);`);
await step('git app settings', `${open('gitapp')} await fill('Папка проекта в репозитории', '/static'); await fill('Деплоить, только если изменились', 'static/**'); await fill('Предпросмотр для pull request', true); await fill('Перед деплоем', 'true'); for (const d of vis('main details')) d.open = true; await sl(100); await fill('Скачивать подмодули git', false); await fill('Передавать переменные в сборку как секреты', true); await press('Сохранить');`);
await step('Dockerfile text', `${open('inline')} await fill('Текст Dockerfile', 'FROM nginx:alpine\\nRUN echo two > /usr/share/nginx/html/index.html'); await press('Сохранить'); const a = (await api1('GET', '/applications')).find((x) => x.name === 'inline'); if (!a.dockerfile.includes('echo two')) throw new Error('kept ' + a.dockerfile);`);
await step('service settings', `${open('stack')} await fill('Описание', 'стек'); await fill('Файл Docker Compose', 'services:\\n  web:\\n    image: nginx:alpine\\n    environment:\\n      - A=1\\n'); await press('Сохранить');`);
await step('service parts', `await nav('Части сервиса', 0); await press('Настройки части', 'main .card').catch(async () => press('настройки', 'main .card')); await fill('Адреса', 'http://stack.example.com'); await press('Сохранить', 'main .card');`);
await step('service logs, tasks, variables', `await nav('Логи', 0); await nav('Задачи', 0); await nav('Переменные окружения', 0);`);
await step('database settings', `${open('mainpg')} await fill('Описание', 'база'); await fill('Память', '512m'); for (const d of vis('main details')) d.open = true; await sl(100); await fill('Свои настройки', 'max_connections = 50'); await press('Сохранить'); await nav('Логи', 0); await nav('Переменные окружения', 0);`);
await step('variables', `${open('web')} await nav('Переменные окружения', 0); await press('добавить'); await fill('Имя', 'COLOR'); await fill('Значение', 'red'); await press('Добавить'); await press('Изменить', 'main .card'); const t = document.querySelector('main td textarea'); Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value').set.call(t, 'blue'); t.dispatchEvent(new Event('input', { bubbles: true })); await sl(80); await press('Сохранить'); await press('Удалить', 'main .card'); await yes();`);
await step('volume', `await nav('Диски и файлы', 0); await press('подключить'); await fill('Название тома', 'uploads'); await fill('Где она будет в контейнере', '/up'); await press('Подключить'); if (!document.querySelector('main').innerText.includes('/up')) throw new Error('not in the list');`);
await step('volume copies', `await press('копии', 'main .card'); await press('делать копии', 'main .card'); await press('Сохранить расписание', 'main .card'); await press('сделать сейчас', 'main .card'); await press('убрать', 'main .card'); await yes();`, { expect: /^404 GET .*Storage backup schedule not found/ });
await step('volume is taken off', `await press('Отключить', 'main .card'); await yes();`);
await step('a file in the container', `await press('подключить'); await fill('Что подключить', 'file'); await fill('Где она будет в контейнере', '/etc/bastion.conf'); await fill('Содержимое файла', 'a=1'); await press('Подключить');`);
await step('task', `await nav('Задачи', 0); await press('задача'); await fill('Название', 'date'); await fill('Команда', 'date'); await press('Добавить'); await press('Изменить', 'main .card'); await fill('Команда', 'date -u'); await press('Сохранить'); await press('запустить', 'main .card'); for (let i = 0; i < 20; i++) { await sl(2000); if (vis('main .cf-box').length) await press('запуски', 'main .card'); await press('запуски', 'main .card'); if (/UTC|готово/.test(document.querySelector('main .card').innerText)) break; } const text = document.querySelector('main .card').innerText; await press('Удалить', 'main .card'); await yes(); if (!/UTC|готово/.test(text)) throw new Error('no result: ' + text.slice(-300));`);
await step('previews', `${open('gitapp')} await nav('Предпросмотры', 0);`);
await step('deploys and earlier versions', `${open('web')} await nav('Деплои', 0); await press('вернуть прежнюю версию'); await press('ход').catch(() => 0);`);
await step('tags', `await nav('Ещё', 0); await type('новая метка', 'prod'); await press('добавить', 'main .card');`);
await shot('more');
await step('clone', `await type('название копии', 'web-copy'); await press('скопировать', 'main .card'); if (vis('main .cf-confirm').length) await yes(); await sl(3000); if (!(await api1('GET', '/applications')).some((a) => a.name.startsWith('web-copy'))) throw new Error('no copy: ' + (await api1('GET', '/applications')).map((a) => a.name));`);
await step('deploy by tag', `${section('Команда и журнал')} await nav('Метки', 1); await press('деплой всех'); await yes();`);

// A copy of the database, a change after it, and the copy brought back.
// More requests than Coolify takes: the open form must stay, and saving must
// go through once Coolify answers again.
await step('too many requests', `${open('web')} await fill('Описание', 'после паузы'); for (let k = 0; k < 50; k++) { const r = await Promise.all(Array.from({ length: 6 }, () => window.go.desktop.App.CoolifyCall('cooltest', 'GET', '/version', ''))); if (r.some((x) => x.code === 429)) break; } if (!window.reqs.some((r) => r.code === 429)) throw new Error('Coolify did not refuse'); vis('main button').filter((b) => b.textContent.trim() === 'Сохранить').pop().click(); for (let i = 0; i < 90; i++) { await sl(1000); if (!vis('main nav.cf-subnav').length) throw new Error('the screen was taken away'); const a = window.reqs.findLast((r) => r.m === 'PATCH'); if (a?.code === 200 && a.at > Date.now() - 90000) { await sl(3000); const d = vis('main label').find((l) => l.textContent.trim().startsWith('Описание')).querySelector('input').value; if (d !== 'после паузы') throw new Error('the field holds ' + d); return 'saved after ' + (i + 1) + ' s'; } } throw new Error('not saved');`, { expect: /^429 /, ms: 240000 });

// Asked from the database itself, past Coolify and Bastion.
let pg = '';
const sql = (q) => execFileSync('sudo', ['docker', 'exec', pg, 'psql', '-U', 'postgres', '-d', 'postgres', '-tAc', q], { encoding: 'utf8' }).trim();
async function same(name, fn) {
  count++;
  try {
    console.log('ok   ' + name + ': ' + (await fn()));
  } catch (e) {
    failed.push(name);
    console.log('FAIL ' + name + ': ' + String(e.message).slice(0, 600));
  }
}
await same('data before the copy', async () => {
  pg = await js(`api1('GET', '/databases').then((l) => l.find((d) => d.name === 'mainpg').uuid)`);
  await until('postgres', () => { try { return sql('select 1') === '1'; } catch { return false; } });
  sql("create table notes(t text)");
  sql("insert into notes values ('важное'), ('ещё одно')");
  return sql("select string_agg(t, ', ') from notes");
});
await step('backup is made', `${open('mainpg')} await nav('Резервные копии', 0); await press('расписание копий'); await fill('Хранить на сервере, штук', '3'); await press('Создать'); await press('сделать сейчас', 'main .card'); const db = (await api1('GET', '/databases')).find((d) => d.name === 'mainpg'); for (let i = 0; i < 40; i++) { const b = await api1('GET', '/databases/' + db.uuid + '/backups'); const id = b[0]?.uuid; const e = id && (await api1('GET', '/databases/' + db.uuid + '/backups/' + id + '/executions')); const x = (e?.executions ?? e ?? [])[0]; window.last = x?.status + ' ' + (x?.message ?? ''); if (x?.status === 'success') return x.filename; if (x?.status === 'failed') break; await sl(3000); } throw new Error('copy: ' + window.last);`);
await same('data is spoiled after the copy', async () => {
  sql("update notes set t = 'испорчено'");
  sql('create table extra(x int)');
  return sql("select string_agg(t, ', ') from notes");
});
await step('backup is brought back', `await press('копии', 'main .card'); if (!vis('main button').some((b) => b.textContent.trim() === 'восстановить')) await press('копии', 'main .card'); await press('восстановить', 'main .card'); await fill('Сначала удалить то, что есть в базе', true); await press('Восстановить…', 'main .card'); await yes(); for (let i = 0; i < 40; i++) { const t = document.querySelector('main').innerText; if (t.includes('База восстановлена')) return 'restored'; if (/не удалось восстановить|Не получилось|Восстановление не удалось/i.test(t)) throw new Error(t.slice(-900)); await sl(2000); } throw new Error('no end: ' + document.querySelector('main').innerText.slice(-900));`);
await same('the data is as it was', async () => {
  const got = sql("select string_agg(t, ', ') from notes");
  if (got !== 'важное, ещё одно') throw new Error('now: ' + got);
  return got;
});
await shot('restore');
await step('one copy and the schedule are removed', `await press('Закрыть', 'main .card').catch(() => 0); if (!vis('main button[title="Удалить копию"]').length) await press('копии', 'main .card'); await press('Удалить копию', 'main .card'); await yes(); await press('Удалить расписание', 'main .card'); await yes();`);

// The screen has to follow by itself, and Docker has to agree with it.
const appUuid = await js(`api1('GET', '/applications').then((l) => l.find((a) => a.name === 'web').uuid)`);
const up = () => execFileSync('sudo', ['docker', 'ps', '--format', '{{.Names}}'], { encoding: 'utf8' }).split('\n').filter((n) => n.startsWith(appUuid)).length;
const follows = (button) => `for (let i = 0; i < 120; i++) { if (vis('main button').some((b) => b.textContent.trim() === '${button}')) return 'after ' + i + ' s'; await sl(1000); } throw new Error('the screen still shows: ' + vis('main .pill').map((p) => p.textContent).join(', ') + '; Coolify says ' + (await api1('GET', '/applications/${appUuid}')).status);`;
await same('it runs in Docker', async () => { if (!up()) throw new Error('no container'); return up(); });
await step('stop', `${open('web')} await press('остановить'); if (vis('main .cf-confirm').length) await yes(); ${follows('запустить')}`, { ms: 200000 });
await same('Docker has stopped it', async () => { if (up()) throw new Error('still ' + up()); return 'yes'; });
await step('start', `await press('запустить'); await nav('Настройки', 0); ${follows('остановить')}`, { ms: 200000 });
await same('Docker runs it again', async () => { await until('container', () => up() > 0); return 'yes'; });
for (const [kind, name] of [['applications', 'inline'], ['services', 'kuma'], ['databases', 'lite']])
  await step('remove ' + name, `${open(name)} await nav('Удаление', 0); const i = vis('main .card input[type=text]')[0]; if (i) { Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set.call(i, ${JSON.stringify(name)}); i.dispatchEvent(new Event('input', { bubbles: true })); await sl(100); } const b = vis('main .card button').filter((b) => /danger/.test(b.className)).pop(); b.click(); await idle(); if (vis('main .cf-confirm').length) await yes(); for (let k = 0; k < 20; k++) { if (!(await api1('GET', '/${kind}')).some((x) => x.name === ${JSON.stringify(name)})) return; await sl(2000); } throw new Error('still there');`);

const all = await js('window.reqs.length');
const kinds = await js(`new Set(window.reqs.filter((r) => r.m !== 'GET').map((r) => r.m + ' ' + r.p.split('?')[0].replace(/\\/[a-z0-9]{20,}/g, '/*').replace(/\\/\\d+/g, '/*'))).size`);
// Wails' own script stumbles when its page is open in an ordinary browser.
const ours = scriptErrors.filter((e) => !e.includes('/wails/ipc.js'));
if (ours.length) {
  failed.push('script errors');
  console.log('FAIL script errors:\n' + [...new Set(ours)].join('\n').slice(0, 3000));
}
console.log(`\n${count} steps, ${failed.length} failed; ${all} requests, ${kinds} different kinds of changes`);
if (failed.length) {
  console.log(failed.map((f) => ' - ' + f).join('\n'));
  process.exit(1);
}
process.exit(0);
