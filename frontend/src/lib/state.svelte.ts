import type { desktop, stats, inventory } from '../../wailsjs/go/models';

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

export type View = 'welcome' | 'server' | 'settings';
export type Tab = 'overview' | 'stats' | 'security' | 'services' | 'docker' | 'logs' | 'playbooks' | 'plugins' | 'files' | 'terminal' | 'journal';

export const app = $state({
  ready: false,
  info: null as desktop.AppInfo | null,
  servers: [] as desktop.ServerView[],
  selected: '' as string,
  view: 'welcome' as View,
  tab: 'overview' as Tab,
  history: {} as Record<string, stats.History>,
  snapshots: {} as Record<string, stats.Snapshot>,
  snapErrors: {} as Record<string, string>,
  stages: {} as Record<string, StageEvent[]>,
  routes: {} as Record<string, any>,
  prompts: [] as Prompt[],
  toasts: [] as Toast[],
  theme: (localStorage.getItem('bastion.theme') as 'dark' | 'light') || 'dark',
  wizard: null as null | { edit?: inventory.Server },
  filter: '',
  infoLine: '',
});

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

export function setTheme(t: 'dark' | 'light') {
  app.theme = t;
  localStorage.setItem('bastion.theme', t);
  document.documentElement.dataset.theme = t;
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
