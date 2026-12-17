// Terminal sessions live here, not in the Terminal screen, so that they keep
// running while another tab or another server is on screen. Each session owns
// its xterm and the element it draws in; the screen only shows the active one.
import { Terminal as XTerm } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import { SearchAddon } from '@xterm/addon-search';
import { WebglAddon } from '@xterm/addon-webgl';
import { WebLinksAddon } from '@xterm/addon-web-links';
import { EventsOn, BrowserOpenURL, ClipboardGetText, ClipboardSetText } from '../../wailsjs/runtime/runtime';
import { api } from './events';
import { app, toast, errText } from './state.svelte';
import { b64decode, b64encode } from './format';
import { isMac } from './platform';

export type TermTab = {
  key: string;
  server: string;
  /** What the tab shows: the name the user gave, else what the shell reports, else "Терминал N". */
  title: string;
  named: boolean;
  /** Why the session ended; empty while it runs. */
  exited: string;
};
export type Snippet = { name: string; cmd: string };

type Handle = {
  term: XTerm;
  fit: FitAddon;
  search: SearchAddon;
  el: HTMLDivElement;
  shell: string;
  off: (() => void)[];
  opened: boolean;
  /** GPU drawing, only while the terminal is on screen: a page may hold few GL contexts. */
  gl: WebglAddon | null;
  sizeTimer: number;
  starting: boolean;
  /** Typed into the new session once the shell has shown its prompt. */
  command: string;
};

const FONT_KEY = 'bastion.term.font';
const SNIP_KEY = 'bastion.term.snippets';
const FONT_MIN = 10;
const FONT_MAX = 22;

function stored<T>(key: string, fallback: T): T {
  try {
    const v = JSON.parse(localStorage.getItem(key) ?? 'null');
    return v ?? fallback;
  } catch {
    return fallback;
  }
}

export const terms = $state({
  tabs: [] as TermTab[],
  active: {} as Record<string, string>,
  fontSize: Math.min(FONT_MAX, Math.max(FONT_MIN, Number(stored(FONT_KEY, 13)) || 13)),
  snippets: (Array.isArray(stored<Snippet[]>(SNIP_KEY, [])) ? stored<Snippet[]>(SNIP_KEY, []) : []).filter((s) => s && typeof s.name === 'string' && typeof s.cmd === 'string'),
  searching: false,
  found: { index: -1, count: 0 },
});

const handles = new Map<string, Handle>();
let seq = 0;

function palette(dark: boolean) {
  return dark
    ? { background: '#0e1016', foreground: '#e6e9ef', cursor: '#5eead4', selectionBackground: 'rgba(94,234,212,0.25)', black: '#1d2230', brightBlack: '#4c5366', red: '#fb7185', green: '#4ade80', yellow: '#fbbf24', blue: '#7dd3fc', magenta: '#c4b5fd', cyan: '#5eead4', white: '#e6e9ef' }
    : { background: '#ffffff', foreground: '#171b26', cursor: '#0d9488', selectionBackground: 'rgba(13,148,136,0.2)', black: '#171b26', brightBlack: '#6b7387', red: '#be123c', green: '#15803d', yellow: '#b45309', blue: '#0369a1', magenta: '#6d4fd6', cyan: '#0f9b8e', white: '#f4f5f8' };
}

export function tabsOf(server: string): TermTab[] {
  return terms.tabs.filter((t) => t.server === server);
}
function tabOf(key: string): TermTab | undefined {
  return terms.tabs.find((t) => t.key === key);
}

/** Single-quotes text for the remote shell. */
export function shq(s: string): string {
  return "'" + s.replace(/'/g, `'\\''`) + "'";
}

/**
 * Adds a session for the server and makes it the one on screen. It connects
 * when the Terminal screen first shows it. `command` is typed and run in it.
 */
export function newTab(server: string, opts: { title?: string; command?: string } = {}): string {
  const key = `t${++seq}`;
  const taken = new Set(tabsOf(server).map((t) => t.title));
  let n = 1;
  while (taken.has(`Терминал ${n}`)) n++;
  const term = new XTerm({
    fontFamily: 'JetBrains Mono Variable, Menlo, Cascadia Mono, Consolas, monospace',
    fontSize: terms.fontSize,
    lineHeight: 1.2,
    cursorBlink: true,
    theme: palette(app.theme === 'dark'),
    allowProposedApi: true,
    scrollback: 10000,
    macOptionIsMeta: true,
  });
  const fit = new FitAddon();
  const search = new SearchAddon();
  term.loadAddon(fit);
  term.loadAddon(search);
  term.loadAddon(new WebLinksAddon((_e, uri) => BrowserOpenURL(uri)));
  const el = document.createElement('div');
  el.style.height = '100%';
  const h: Handle = { term, fit, search, el, shell: '', off: [], opened: false, gl: null, sizeTimer: 0, starting: false, command: opts.command ?? '' };
  handles.set(key, h);
  terms.tabs.push({ key, server, title: opts.title || `Терминал ${n}`, named: !!opts.title, exited: '' });
  terms.active[server] = key;

  term.onData((d) => {
    if (h.shell) void api.ShellInput(h.shell, b64encode(d));
  });
  // Dragging the window edge changes the size many times a second; the server
  // needs only the last one.
  term.onResize(() => {
    clearTimeout(h.sizeTimer);
    h.sizeTimer = window.setTimeout(() => {
      if (h.shell) void api.ShellResize(h.shell, h.term.cols, h.term.rows);
    }, 80);
  });
  // Shells announce "user@host: ~/dir" as the window title: a better tab name
  // than a number, unless the user chose one.
  term.onTitleChange((t) => {
    const tab = tabOf(key);
    const clean = t.replace(/[\x00-\x1f]/g, '').trim();
    if (tab && !tab.named && clean) tab.title = clean.length > 40 ? '…' + clean.slice(-39) : clean;
  });
  search.onDidChangeResults((r) => {
    if (terms.active[server] === key) terms.found = { index: r.resultIndex, count: r.resultCount };
  });
  term.attachCustomKeyEventHandler((e) => hotkey(e, server, key));
  return key;
}

// ⌘ on macOS, Ctrl+Shift elsewhere: plain Ctrl combinations belong to the shell.
function hotkey(e: KeyboardEvent, server: string, key: string): boolean {
  if (e.type !== 'keydown' || e.altKey) return true;
  const on = isMac ? e.metaKey && !e.ctrlKey : e.ctrlKey && e.shiftKey;
  if (!on) return true;
  const k = e.key.toLowerCase();
  const digit = /^Digit[1-9]$/.test(e.code) ? Number(e.code.slice(5)) : 0;
  let hit = true;
  if (k === 'f') terms.searching = true;
  else if (k === 't') newTab(server);
  else if (k === '=' || k === '+') setFont(terms.fontSize + 1);
  else if (k === '-' || k === '_') setFont(terms.fontSize - 1);
  else if (k === '0' || e.code === 'Digit0') setFont(13);
  else if (digit && tabsOf(server)[digit - 1]) terms.active[server] = tabsOf(server)[digit - 1].key;
  else if (!isMac && k === 'c') void copy(key);
  else if (!isMac && k === 'v') void paste(key);
  else hit = false;
  if (!hit) return true;
  e.preventDefault();
  e.stopPropagation();
  return false;
}

// Whether the GPU really draws WebGL here. Without a graphics driver (virtual
// machines, remote desktop) it is emulated and slower than plain DOM drawing.
let glWorks: boolean | undefined;
function canUseGL(): boolean {
  if (isMac) return false; // WebKit's DOM drawing is smooth already
  if (glWorks === undefined) {
    const gl = document.createElement('canvas').getContext('webgl2', { failIfMajorPerformanceCaveat: true });
    glWorks = !!gl;
    gl?.getExtension('WEBGL_lose_context')?.loseContext();
  }
  return glWorks;
}

function accelerate(h: Handle) {
  if (h.gl || !canUseGL()) return;
  const gl = new WebglAddon();
  // The driver restarted or the computer slept: go on with DOM drawing.
  gl.onContextLoss(() => {
    gl.dispose();
    if (h.gl === gl) h.gl = null;
  });
  try {
    h.term.loadAddon(gl);
    h.gl = gl;
  } catch {
    gl.dispose();
    glWorks = false;
  }
}

function decelerate(h: Handle) {
  h.gl?.dispose();
  h.gl = null;
}

// The terminal's letters are measured and drawn into the GPU's letter sheet
// once: the font has to be there first, or they stay in the fallback font.
const fontReady = Promise.race([
  Promise.all(['Aa', 'Жж'].map((s) => document.fonts.load("13px 'JetBrains Mono Variable'", s))),
  new Promise((r) => setTimeout(r, 1500)),
]).catch(() => undefined);

/** Frees what a terminal holds only for drawing; its session goes on. */
export function detach(key: string) {
  const h = handles.get(key);
  if (h) decelerate(h);
}

/** Puts the session's terminal into `host` and connects it if it is new. */
export async function attach(key: string, host: HTMLElement) {
  await fontReady;
  const h = handles.get(key);
  const tab = tabOf(key);
  // The user may have moved on while the font was loading.
  if (!h || !tab || !host.isConnected || terms.active[tab.server] !== key) return;
  for (const [k, other] of handles) if (k !== key) decelerate(other);
  if (h.el.parentElement !== host) host.replaceChildren(h.el);
  if (!h.opened) {
    h.term.open(h.el);
    h.opened = true;
  }
  accelerate(h);
  h.term.focus();
  // xterm measures its letters only once it has been drawn: fitting before the
  // next frame would leave a new terminal at 80×24, and the shell would be
  // told that size.
  requestAnimationFrame(() => {
    if (!handles.has(key)) return;
    refit(key);
    if (!h.shell && !h.starting && !tab.exited) void start(key);
  });
}

export function refit(key: string) {
  const h = handles.get(key);
  if (!h?.opened || !h.el.isConnected) return;
  try {
    h.fit.fit();
  } catch {
    /* not laid out yet */
  }
}

async function start(key: string) {
  const h = handles.get(key);
  const tab = tabOf(key);
  if (!h || !tab) return;
  h.starting = true;
  let id = '';
  try {
    id = await api.OpenShell(tab.server, h.term.cols, h.term.rows);
  } catch (e) {
    tab.exited = errText(e).split('\n')[0];
    h.term.write(`\r\n\x1b[2m[${tab.exited}]\x1b[0m\r\n`);
    return;
  } finally {
    h.starting = false;
  }
  if (!handles.has(key)) {
    void api.CloseShell(id); // the tab was closed while connecting
    return;
  }
  h.shell = id;
  tab.exited = '';
  // The window may have been resized while the shell was being opened.
  void api.ShellResize(id, h.term.cols, h.term.rows);
  let first = true;
  h.off.push(
    EventsOn(`shell:data:${id}`, (b64: string) => {
      h.term.write(b64decode(b64));
      if (first) {
        first = false;
        const c = h.command;
        h.command = '';
        if (c) setTimeout(() => h.shell === id && void api.ShellInput(id, b64encode(c + '\r')), 350);
      }
    }),
    EventsOn(`shell:exit:${id}`, (msg: string) => {
      if (h.shell !== id) return;
      unhook(h);
      // "Process exited with status N" is only the last command's result:
      // nothing the user needs to read.
      tab.exited = !msg || /exited with status \d+/i.test(msg) ? 'сеанс завершён' : msg;
      h.term.write(`\r\n\x1b[2m[${tab.exited}]\x1b[0m\r\n`);
    }),
  );
}

function unhook(h: Handle) {
  for (const off of h.off) off();
  h.off = [];
  h.shell = '';
}

/** Starts a fresh shell in the same tab; what was on screen stays above. */
export function restart(key: string) {
  const h = handles.get(key);
  const tab = tabOf(key);
  if (!h || !tab || h.starting) return;
  const old = h.shell;
  unhook(h);
  if (old) void api.CloseShell(old);
  tab.exited = '';
  void start(key);
  h.term.focus();
}

export function closeTab(key: string) {
  const h = handles.get(key);
  const tab = tabOf(key);
  if (h) {
    const old = h.shell;
    unhook(h);
    if (old) void api.CloseShell(old);
    clearTimeout(h.sizeTimer);
    decelerate(h);
    h.term.dispose();
    h.el.remove();
    handles.delete(key);
  }
  if (!tab) return;
  const mine = tabsOf(tab.server);
  const at = mine.findIndex((t) => t.key === key);
  terms.tabs.splice(terms.tabs.indexOf(tab), 1);
  if (terms.active[tab.server] === key) {
    const next = mine[at + 1] ?? mine[at - 1];
    if (next) terms.active[tab.server] = next.key;
    else delete terms.active[tab.server];
  }
}

/** Drops sessions of servers that are no longer in the list. */
export function prune(alive: string[]) {
  for (const t of [...terms.tabs]) if (!alive.includes(t.server)) closeTab(t.key);
}

export function rename(key: string, title: string) {
  const tab = tabOf(key);
  if (!tab) return;
  const t = title.trim();
  if (t) {
    tab.title = t.slice(0, 40);
    tab.named = true;
  }
}

export function focus(key: string) {
  handles.get(key)?.term.focus();
}

/** Types text at the prompt; with `run` it is also executed. */
export function send(key: string, text: string, run: boolean) {
  const h = handles.get(key);
  if (!h?.shell) {
    toast('error', 'Сеанс в этой вкладке завершён. Нажмите «Открыть заново».');
    return;
  }
  if (run) void api.ShellInput(h.shell, b64encode(text + '\r'));
  else h.term.paste(text);
  h.term.focus();
}

/** Everything the session has printed, as plain text. */
export function textOf(key: string): string {
  const h = handles.get(key);
  if (!h) return '';
  const b = h.term.buffer.active;
  const out: string[] = [];
  for (let i = 0; i < b.length; i++) {
    const line = b.getLine(i);
    if (!line) continue;
    // A long line is stored as several rows: glue them back and keep the
    // spaces at the fold.
    const s = line.translateToString(!b.getLine(i + 1)?.isWrapped);
    if (line.isWrapped && out.length) out[out.length - 1] += s;
    else out.push(s);
  }
  while (out.length && !out[out.length - 1].trim()) out.pop();
  return out.join('\n') + (out.length ? '\n' : '');
}

async function toClipboard(text: string) {
  try {
    if (await ClipboardSetText(text)) return;
  } catch {
    /* not running inside the app window */
  }
  await navigator.clipboard.writeText(text);
}

/** Copies the selection, or the whole output when nothing is selected. */
export async function copy(key: string) {
  const h = handles.get(key);
  if (!h) return;
  const sel = h.term.getSelection();
  const text = sel || textOf(key);
  if (!text) {
    toast('info', 'Копировать пока нечего.');
    return;
  }
  try {
    await toClipboard(text);
    toast('ok', sel ? 'Выделенное скопировано.' : 'Весь вывод скопирован.');
  } catch {
    toast('error', 'Не удалось скопировать.');
  }
  h.term.focus();
}

export async function paste(key: string) {
  const h = handles.get(key);
  if (!h) return;
  let text = '';
  try {
    text = await ClipboardGetText();
  } catch {
    try {
      text = await navigator.clipboard.readText();
    } catch {
      toast('error', 'Не удалось прочитать буфер обмена.');
      return;
    }
  }
  if (!h.shell) {
    toast('error', 'Сеанс в этой вкладке завершён. Нажмите «Открыть заново».');
    return;
  }
  if (text) h.term.paste(text);
  h.term.focus();
}

/** Wipes the screen and the scrollback, like ⌘K in Terminal.app; the prompt line stays. */
export function clear(key: string) {
  const h = handles.get(key);
  if (!h) return;
  h.term.clear();
  h.term.focus();
}

export function setFont(px: number) {
  terms.fontSize = Math.min(FONT_MAX, Math.max(FONT_MIN, Math.round(px)));
  localStorage.setItem(FONT_KEY, String(terms.fontSize));
  applyLook();
}

/** Brings every session in line with the theme and font size. */
export function applyLook() {
  const theme = palette(app.theme === 'dark');
  for (const [key, h] of handles) {
    h.term.options.theme = theme;
    if (h.term.options.fontSize !== terms.fontSize) {
      h.term.options.fontSize = terms.fontSize;
      refit(key);
    }
  }
}

const marks = {
  // Translucent, so the found text stays readable in both themes.
  matchBackground: '#fbbf2438',
  matchOverviewRuler: '#fbbf24',
  activeMatchBackground: '#fb718566',
  activeMatchBorder: '#fb7185',
  activeMatchColorOverviewRuler: '#fb7185',
};

export function find(key: string, query: string, back: boolean, caseSensitive: boolean) {
  const h = handles.get(key);
  if (!h) return;
  if (!query) {
    h.search.clearDecorations();
    terms.found = { index: -1, count: 0 };
    return;
  }
  const opts = { caseSensitive, decorations: marks };
  if (back) h.search.findPrevious(query, opts);
  else h.search.findNext(query, opts);
}

export function endFind(key: string) {
  const h = handles.get(key);
  terms.searching = false;
  terms.found = { index: -1, count: 0 };
  if (!h) return;
  h.search.clearDecorations();
  h.term.clearSelection();
  h.term.focus();
}

export function saveSnippets(list: Snippet[]) {
  terms.snippets = list;
  localStorage.setItem(SNIP_KEY, JSON.stringify(list));
}
