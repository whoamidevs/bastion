export function bytes(n: number | undefined | null): string {
  if (!n || n < 0) return '0 B';
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB'];
  let v = n;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${i === 0 ? v.toFixed(0) : v.toFixed(1)} ${units[i]}`;
}

export function rate(bps: number | undefined | null): string {
  if (!bps || bps < 1) return '0 B/s';
  const units = ['B/s', 'KB/s', 'MB/s', 'GB/s'];
  let v = bps;
  let i = 0;
  while (v >= 1000 && i < units.length - 1) {
    v /= 1000;
    i++;
  }
  return `${i === 0 ? v.toFixed(0) : v.toFixed(1)} ${units[i]}`;
}

/** Go time.Duration arrives in nanoseconds. */
export function durNs(ns: number | undefined | null): string {
  if (!ns) return '—';
  return durSec(ns / 1e9);
}

export function durSec(s: number): string {
  if (s < 60) return `${Math.round(s)}с`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}м`;
  const h = Math.floor(m / 60);
  if (h < 48) return `${h}ч ${m % 60}м`;
  const d = Math.floor(h / 24);
  return `${d}д ${h % 24}ч`;
}

export function pct(v: number | undefined | null, digits = 0): string {
  if (v === undefined || v === null || Number.isNaN(v)) return '—';
  return `${v.toFixed(digits)}%`;
}

export function ago(iso: string | undefined | null): string {
  if (!iso) return '—';
  const t = new Date(iso).getTime();
  if (!t || t < 0) return '—';
  const s = (Date.now() - t) / 1000;
  if (s < 5) return 'только что';
  return `${durSec(s)} назад`;
}

// Building a formatter takes far longer than using one: keep them.
const clockFmt = new Intl.DateTimeFormat('ru-RU', { hour: '2-digit', minute: '2-digit', second: '2-digit' });
const dayFmt = new Intl.DateTimeFormat('ru-RU', { day: '2-digit', month: '2-digit' });

export function time(iso: string | undefined | null, withDate = false): string {
  if (!iso) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime()) || d.getFullYear() < 1971) return '—';
  const t = clockFmt.format(d);
  if (!withDate) return t;
  return `${dayFmt.format(d)} ${t}`;
}

export function minutes(ns: number): number {
  return Math.round(ns / 60e9);
}

export function scoreColor(score: number): string {
  if (score >= 80) return 'var(--mint)';
  if (score >= 50) return 'var(--amber)';
  return 'var(--rose)';
}

export function scoreClass(score: number): 'mint' | 'amber' | 'rose' {
  if (score >= 80) return 'mint';
  if (score >= 50) return 'amber';
  return 'rose';
}

export function routeLabel(kind: string): string {
  switch (kind) {
    case 'tor':
      return 'через Tor';
    case 'chain':
      return 'цепочка';
    case 'proxy':
      return 'через прокси';
    case 'jump':
      return 'через jump-host';
    default:
      return 'напрямую';
  }
}

/** Human name of an SSH auth method. */
export function authLabel(m?: string): string {
  switch (m) {
    case 'key':
      return 'по ключу';
    case 'agent':
      return 'по ключу из ssh-agent';
    case 'password':
      return 'по паролю';
    case 'keyboard-interactive':
      return 'по паролю/коду';
    default:
      return m ?? '';
  }
}

/** Splits a backend error into the human message and the technical detail. */
export function errLines(err?: string): { msg: string; raw: string } | null {
  if (!err) return null;
  const i = err.indexOf('\nТехнически: ');
  if (i < 0) return { msg: err, raw: '' };
  return { msg: err.slice(0, i), raw: err.slice(i + '\nТехнически: '.length) };
}

/** Human title of a connection stage. */
export function stageTitle(stage: string, server?: { uses_tor?: boolean; route_kind?: string; route_string?: string }): string {
  const via = server?.uses_tor ? 'через Tor' : server?.route_kind === 'direct' || !server?.route_kind ? 'напрямую' : 'через ' + (server?.route_string ?? 'прокси');
  switch (stage) {
    case 'tor':
      return 'Подключаюсь к сети Tor';
    case 'tcp':
      return `Соединяюсь с сервером ${via}`;
    case 'handshake':
      return 'Устанавливаю защищённое SSH-соединение';
    case 'hostkey':
      return 'Проверяю ключ сервера';
    case 'auth':
      return 'Вхожу на сервер';
    case 'ready':
      return 'Подключено';
    case 'probe':
      return 'Узнаю, какой адрес видит сервер';
    default:
      return stage;
  }
}

/** Human name of a journal event. */
export function eventLabel(ev: string): string {
  switch (ev) {
    case 'connect':
      return 'подключение';
    case 'hostkey':
      return 'ключ сервера запомнен';
    case 'hostkey-forget':
      return 'старый ключ сервера забыт';
    case 'password-forget':
      return 'сохранённый пароль удалён';
    case 'docker':
      return 'docker';
    case 'cleanup':
      return 'очистка';
    case 'save':
      return 'сервер сохранён';
    case 'delete':
      return 'сервер удалён';
    case 'plan':
      return 'план проверен';
    case 'apply':
      return 'применение';
    case 'confirm':
      return 'подтверждено';
    case 'rollback':
      return 'откат';
    case 'fail':
      return 'ошибка';
    case 'file':
      return 'файлы';
    case 'drift':
      return 'изменено не через Bastion Terminal';
    case 'drift-accept':
      return 'изменения приняты';
    case 'key-remove':
      return 'ключ удалён';
    case 'unban':
      return 'блокировка снята';
    case 'whitelist':
      return 'адрес в исключениях';
    case 'reboot':
      return 'перезагрузка';
    case 'encrypt':
      return 'шифрование';
    case 'log-download':
      return 'лог скачан';
    default:
      return ev;
  }
}

/** Collector notes come from the probe script in English; translate the common ones. */
export function noteLabel(n: string): string {
  const m = n.match(/^(\w+): not available$/);
  if (m) return `${m[1]}: не установлен`;
  if (n.includes('package manager not recognised')) return 'не удалось определить менеджер пакетов, обновления не проверены';
  if (n.includes('probe output truncated')) return 'сервер ответил не полностью, часть данных может отсутствовать';
  return n;
}

export function routeClass(kind: string): string {
  switch (kind) {
    case 'tor':
    case 'chain':
      return 'violet';
    case 'proxy':
    case 'jump':
      return 'sky';
    default:
      return 'dim';
  }
}

export const categoryTitle: Record<string, string> = {
  ssh: 'SSH',
  firewall: 'Фаервол',
  bruteforce: 'Брутфорс',
  updates: 'Обновления',
  users: 'Пользователи',
  system: 'Система',
  network: 'Сеть',
  plugin: 'Плагины',
  'plugin-remove': 'Удаление плагинов',
};

export const severityTitle: Record<string, string> = {
  critical: 'CRIT',
  high: 'HIGH',
  medium: 'MED',
  low: 'LOW',
  info: 'INFO',
};

export function severityClass(sev: string): string {
  switch (sev) {
    case 'critical':
      return 'solid-rose';
    case 'high':
      return 'rose';
    case 'medium':
      return 'amber';
    case 'low':
      return 'sky';
    default:
      return 'dim';
  }
}

export function statusGlyph(status: string): { glyph: string; cls: string } {
  switch (status) {
    case 'pass':
    case 'applied':
      return { glyph: '✔', cls: 'ok' };
    case 'fail':
    case 'failed':
      return { glyph: '✖', cls: 'bad' };
    case 'warn':
      return { glyph: '▲', cls: 'warn' };
    case 'skipped':
      return { glyph: '↷', cls: 'dim' };
    case 'simulated':
      return { glyph: '◐', cls: 'accent' };
    case 'listed':
    case 'pending':
      return { glyph: '○', cls: 'dim' };
    case 'unknown':
      return { glyph: '?', cls: 'dim' };
    default:
      return { glyph: '·', cls: 'dim' };
  }
}

export function b64encode(s: string): string {
  const bytes = new TextEncoder().encode(s);
  let bin = '';
  bytes.forEach((b) => (bin += String.fromCharCode(b)));
  return btoa(bin);
}

export function b64decode(s: string): Uint8Array {
  const bin = atob(s);
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out;
}

/** Date and time without seconds: "20.11 14:05", with the year when it is not this year. */
export function when(iso: string | undefined | null): string {
  if (!iso) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime()) || d.getFullYear() < 1971) return '—';
  const sameYear = d.getFullYear() === new Date().getFullYear();
  const date = d.toLocaleDateString('ru-RU', { day: '2-digit', month: '2-digit', ...(sameYear ? {} : { year: 'numeric' }) });
  const t = d.toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit' });
  return `${date} ${t}`;
}

/** The first real hop of a route is Tor: nothing outside Tor sees the user's address. */
export function torFirst(hops: { Kind: string }[] | undefined | null): boolean {
  for (const h of hops ?? []) {
    if (h.Kind === 'direct') continue;
    return h.Kind === 'tor';
  }
  return false;
}
