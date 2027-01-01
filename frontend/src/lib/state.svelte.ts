import type { desktop, stats, inventory } from '../../wailsjs/go/models';
import { WindowSetDarkTheme, WindowSetLightTheme } from '../../wailsjs/runtime/runtime';
import { os } from './platform';
import { readLook, writeLook, type Look } from './look';
import { crossfade } from './motion';

export type Prompt = {
  id: string;
  kind: 'secret' | 'confirm' | 'challenge';
  title: string;
  body?: string;
  questions?: string[];
  echos?: boolean[];
  can_remember?: boolean;
};

export type Toast = { id: number; kind: 'info' | 'ok' | 'warn' | 'error'; text: string };
export type StageEvent = { id: string; stage: string; detail?: string; at: number };

export type View = 'welcome' | 'server' | 'settings' | 'keys';
export type SecTab = 'checks' | 'compromise' | 'encrypt' | 'logins' | 'bans' | 'ports' | 'users' | 'scheduled' | 'drift';
export type Tab = 'overview' | 'stats' | 'security' | 'services' | 'docker' | 'coolify' | 'logs' | 'playbooks' | 'plugins' | 'files' | 'terminal' | 'journal';

const stored = readLook();
const systemDark = window.matchMedia('(prefers-color-scheme: dark)');

export const app = $state({
  ready: false,
  setup: false, // the first setup is on screen instead of the app
  firstLook: !stored.chosen, // nothing was ever chosen here: most likely the first start
  info: null as desktop.AppInfo | null,
  servers: [] as desktop.ServerView[],
  selected: '' as string,
  view: 'welcome' as View,
  tab: 'overview' as Tab,
  secTab: 'checks' as SecTab,
  drift: {} as Record<string, string[]>, // watched files changed outside Bastion, by server
  vaultClosed: {} as Record<string, boolean>, // encrypted storage waits for its password, by server
  palette: false,
  ask: '' as '' | 'reboot' | 'issue' | 'junk', // a dialog another screen should open (command palette)
  snapErrors: {} as Record<string, string>,
  stages: {} as Record<string, StageEvent[]>,
  routes: {} as Record<string, any>,
  prompts: [] as Prompt[],
  toasts: [] as Toast[],
  look: stored.look,
  theme: 'dark' as 'dark' | 'light', // what the look comes to right now
  wizard: null as null | { edit?: inventory.Server },
  baseline: '' as string, // server id the «new server in 5 minutes» wizard is open for
  keysFor: '' as string, // server the key manager should offer to switch keys on
  filter: '',
  infoLine: '',
  painted: 0, // when the page last took on a look; the colours are readable from then on
  update: null as desktop.UpdateInfo | null, // a newer version is out
  updateOpen: false, // its dialog
});

// Numbers from the servers, new every few seconds and always replaced whole.
// Kept raw: making each of the thousands of values reactive costs more than
// drawing them.
class Live {
  snapshots = $state.raw<Record<string, stats.Snapshot>>({});
  history = $state.raw<Record<string, stats.History>>({});
}
export const live = new Live();

let toastSeq = 0;

export function toast(kind: Toast['kind'], text: string, ttl = 5000) {
  const id = ++toastSeq;
  app.toasts.push({ id, kind, text });
  setTimeout(() => {
    const i = app.toasts.findIndex((t) => t.id === id);
    if (i >= 0) app.toasts.splice(i, 1);
  }, ttl);
}

export function selectedServer(): desktop.ServerView | undefined {
  return app.servers.find((s) => s.ID === app.selected);
}

/** Changes the look and remembers it. */
export function setLook(change: Partial<Look>) {
  Object.assign(app.look, change);
  writeLook(app.look);
  applyLook();
}

export const setTheme = (t: 'dark' | 'light') => setLook({ mode: t });

systemDark.addEventListener('change', () => app.look.mode === 'auto' && applyLook());

/** Puts the chosen look on the page. */
export function applyLook() {
  const t = app.look.mode === 'auto' ? (systemDark.matches ? 'dark' : 'light') : app.look.mode;
  const page = document.documentElement.dataset;
  const paint = () => {
    page.theme = t;
    page.skin = app.look[t];
    page.accent = app.look.accent;
    app.painted = performance.now();
  };
  app.theme = t;
  if (app.ready) crossfade(paint);
  else paint();
  // Windows draws its own title bar: keep it in the app's theme.
  if (os === 'windows') {
    try {
      if (t === 'dark') WindowSetDarkTheme();
      else WindowSetLightTheme();
    } catch {
      /* browser preview: no Wails runtime */
    }
  }
}

export function openServer(id: string, tab?: Tab) {
  app.selected = id;
  app.view = 'server';
  if (tab) app.tab = tab;
}

export function errText(e: unknown): string {
  if (!e) return 'неизвестная ошибка';
  if (typeof e === 'string') return e;
  if (e instanceof Error) return e.message;
  return String(e);
}

export function openSecurity(sub: SecTab) {
  app.secTab = sub;
  app.tab = 'security';
}

/** Opens a playbook on the Playbooks tab, optionally with settings filled in. */
export function openPlaybook(id: string, vars?: Record<string, string>) {
  try {
    sessionStorage.setItem('bastion.playbook', id);
    if (vars) sessionStorage.setItem('bastion.playbook.vars', JSON.stringify(vars));
    else sessionStorage.removeItem('bastion.playbook.vars');
  } catch {
    /* no storage */
  }
  app.tab = 'playbooks';
}

/** Opens a remote folder (or a file's folder) on the Files tab. */
export function openFiles(path: string) {
  try {
    sessionStorage.setItem('bastion.files.open', path);
  } catch {
    /* no storage */
  }
  app.tab = 'files';
}

/** Opens the key manager, optionally focused on one server. */
export function openKeys(serverID = '') {
  app.keysFor = serverID;
  app.view = 'keys';
}
