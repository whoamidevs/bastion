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

export function time(iso: string | undefined | null, withDate = false): string {
  if (!iso) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime()) || d.getFullYear() < 1971) return '—';
  const t = d.toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit', second: '2-digit' });
  if (!withDate) return t;
  return `${d.toLocaleDateString('ru-RU', { day: '2-digit', month: '2-digit' })} ${t}`;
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
      return 'via Tor';
    case 'chain':
      return 'chain';
    case 'proxy':
      return 'proxy';
    case 'jump':
      return 'jump';
    default:
      return 'direct';
  }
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
