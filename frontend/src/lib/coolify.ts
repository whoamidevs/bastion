// Helpers for the Coolify tab: one function to call Coolify's API through the
// SSH session, and the words the screens share.
import { api } from './events';
import { toast } from './state.svelte';

export type Kind = 'application' | 'database' | 'service';

export class CoolifyError extends Error {
  code: number;
  constructor(code: number, message: string) {
    super(message);
    this.code = code;
  }
}

/** Coolify's own words from an error answer, including per-field complaints. */
function detail(body: string): string {
  try {
    const j = JSON.parse(body);
    if (j && typeof j === 'object') {
      const parts: string[] = [];
      if (typeof j.message === 'string') parts.push(j.message);
      else if (typeof j.error === 'string') parts.push(j.error);
      if (j.errors && typeof j.errors === 'object') {
        for (const [k, v] of Object.entries(j.errors)) parts.push(`${k}: ${Array.isArray(v) ? v.join(' ') : String(v)}`);
      }
      if (parts.length) return parts.join(' · ');
    }
  } catch {
    /* not JSON */
  }
  return body.length > 400 ? body.slice(0, 400) + '…' : body;
}

let toldBusy = 0;

/**
 * Sends one request to Coolify (path is below /api/v1) and returns the parsed
 * answer. Throws CoolifyError with a message in plain words otherwise.
 */
export async function cf<T = any>(server: string, method: string, path: string, body?: unknown): Promise<T> {
  const ask = () => api.CoolifyCall(server, method, path, body === undefined ? '' : JSON.stringify(body));
  let r = await ask();
  // Coolify takes 200 requests a minute and turns the rest away before doing
  // anything, so any of them may be sent again.
  for (const wait of [5, 10, 20, 30]) {
    if (r.code !== 429) break;
    if (Date.now() - toldBusy > 60000) {
      toldBusy = Date.now();
      toast('info', 'Coolify принимает не больше 200 запросов в минуту. Подождите немного: Bastion Terminal повторит сам.', 8000);
    }
    await new Promise((ok) => setTimeout(ok, wait * 1000));
    r = await ask();
  }
  if (r.code >= 200 && r.code < 300) {
    if (!r.body) return undefined as T;
    try {
      return JSON.parse(r.body) as T;
    } catch {
      return r.body as unknown as T;
    }
  }
  const raw = detail(r.body);
  let msg: string;
  if (r.code === 0) msg = 'Coolify не ответил. Проверьте, что контейнер coolify запущен.';
  else if (r.code === 401) msg = 'Coolify не принял токен: он отозван или введён с ошибкой. Нажмите «токен» и создайте новый.';
  else if (r.code === 403 && raw.toLowerCase().includes('not allowed to access the api')) msg = 'В Coolify выключен доступ по API. Нажмите «токен» и создайте токен автоматически: это включит доступ.';
  else if (r.code === 403) msg = 'У токена нет права на это действие. Нажмите «токен» и создайте токен с полными правами.';
  else if (r.code === 404 && r.body.includes('"docs"')) msg = 'Установленная версия Coolify этого ещё не умеет. Обновите Coolify в его панели.';
  else if (r.code === 404) msg = 'Coolify не нашёл такой объект: возможно, его уже удалили. Обновите список.';
  else if (r.code === 429) msg = 'Coolify получил слишком много запросов за минуту. Подождите минуту и повторите.';
  else if (r.code === 400 || r.code === 409 || r.code === 422) throw new CoolifyError(r.code, `Coolify не принял данные: ${raw}`);
  else msg = 'Coolify не выполнил запрос.';
  throw new CoolifyError(r.code, `${msg}\nТехнически: HTTP ${r.code}: ${raw}`);
}

export function kindPath(kind: Kind): string {
  return kind === 'application' ? '/applications' : kind === 'database' ? '/databases' : '/services';
}

/** Query string from flags and numbers; empty values are left out. */
export function query(params: Record<string, string | number | boolean | undefined | null>): string {
  const parts = Object.entries(params)
    .filter(([, v]) => v !== undefined && v !== null && v !== '')
    .map(([k, v]) => `${k}=${encodeURIComponent(String(v)).replace(/[!'()*]/g, (c) => '%' + c.charCodeAt(0).toString(16).toUpperCase())}`);
  return parts.length ? '?' + parts.join('&') : '';
}

/** Base64 of the UTF-8 text: how Coolify wants compose files and Dockerfiles. */
export function b64(text: string): string {
  const bytes = new TextEncoder().encode(text);
  let bin = '';
  for (const b of bytes) bin += String.fromCharCode(b);
  return btoa(bin);
}

/** The text behind base64, or the text itself when it is not base64. */
export function unb64(text: string): string {
  const t = text.trim();
  if (!t || t.length % 4 !== 0 || !/^[A-Za-z0-9+/\s]+=*$/.test(t)) return text;
  try {
    return new TextDecoder('utf-8', { fatal: true }).decode(Uint8Array.from(atob(t), (c) => c.charCodeAt(0)));
  } catch {
    return text;
  }
}

export async function copyText(text: string) {
  try {
    await navigator.clipboard.writeText(text);
    toast('ok', 'Скопировано.');
  } catch {
    toast('error', 'Не удалось скопировать.');
  }
}

/** "running:healthy" -> state the UI knows, and the health part. */
export function stateOf(status?: string | null): { state: string; health: string } {
  const [s, h] = (status ?? '').toLowerCase().trim().split(':');
  const state = s.startsWith('running')
    ? 'running'
    : s.startsWith('exited') || s.startsWith('stopped')
      ? 'stopped'
      : s.startsWith('starting') || s.startsWith('restarting') || s.startsWith('in_progress')
        ? 'starting'
        : s.startsWith('degraded')
          ? 'degraded'
          : 'unknown';
  return { state, health: h === 'healthy' || h === 'unhealthy' ? h : '' };
}
export function stateClass(state: string): string {
  return state === 'running' ? 'mint' : state === 'starting' ? 'sky' : state === 'degraded' ? 'amber' : 'dim';
}
export function stateLabel(status?: string | null): string {
  const { state, health } = stateOf(status);
  if (state === 'running') return health === 'unhealthy' ? 'работает, проверка не проходит' : 'работает';
  if (state === 'stopped') return 'остановлен';
  if (state === 'starting') return 'запускается';
  if (state === 'degraded') return 'работает частично';
  return status || 'неизвестно';
}

export function depLabel(s?: string): string {
  return s === 'queued' ? 'в очереди' : s === 'in_progress' ? 'идёт' : s === 'finished' ? 'готово' : s === 'failed' ? 'ошибка' : s?.startsWith('cancelled') ? 'отменён' : s || '';
}
export function depClass(s?: string): string {
  return s === 'finished' ? 'mint' : s === 'failed' ? 'rose' : s?.startsWith('cancelled') ? 'dim' : 'sky';
}
export function depEnded(s?: string): boolean {
  return !!s && (s === 'finished' || s === 'failed' || s.startsWith('cancelled'));
}

/** "2026-12-12T10:11:12.000000Z" -> local date and time, or the text as is. */
export function when(iso?: string | null): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (isNaN(d.getTime())) return iso;
  return d.toLocaleString('ru-RU', { day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit' });
}

export function bytes(n?: number | null): string {
  if (!n || n <= 0) return '';
  const u = ['Б', 'КБ', 'МБ', 'ГБ', 'ТБ'];
  let i = 0;
  let v = n;
  while (v >= 1024 && i < u.length - 1) (v /= 1024), i++;
  return `${parseFloat(v.toFixed(v >= 100 ? 0 : 1))} ${u[i]}`;
}

/** Answers that are a list, or wrap one under a known key. */
export function listOf(v: any, ...keys: string[]): any[] {
  if (Array.isArray(v)) return v;
  if (v && typeof v === 'object') {
    for (const k of [...keys, 'data']) if (Array.isArray(v[k])) return v[k];
  }
  return [];
}
