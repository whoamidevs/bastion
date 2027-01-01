import { EventsOn } from '../../wailsjs/runtime/runtime';
import * as api from '../../wailsjs/go/desktop/App';
import type { desktop } from '../../wailsjs/go/models';
import { app, live, toast, applyLook, type Prompt, type StageEvent } from './state.svelte';
import { errLines } from './format';

type StateEvent = { id: string; state: string; error?: string };
type SnapshotEvent = { id: string; snapshot: any; history: any; error?: string };

export async function refreshServers() {
  const list = (await api.Servers()) ?? [];
  const snaps = { ...live.snapshots };
  for (const s of list) {
    if (s.snapshot) snaps[s.ID] = s.snapshot;
    delete s.snapshot; // read from `live` only
  }
  live.snapshots = snaps;
  app.servers = list;
  if (app.view === 'welcome' && list.length > 0 && !app.selected) {
    app.selected = list[0].ID;
    app.view = 'server';
  }
  if (list.length === 0) {
    app.view = app.view === 'settings' ? 'settings' : 'welcome';
    app.selected = '';
  }
}

export async function refreshInfo() {
  app.info = await api.Info();
}

/** Asks GitHub for a newer version and offers it in a dialog when its file is there. */
export async function checkUpdate(quiet = false) {
  const u = await api.CheckUpdate();
  app.update = u?.ready ? u : null;
  if (!app.update) return u;
  // The answer may come late (through Tor, or once the network is up): a
  // dialog must not catch what is being typed just then.
  if (quiet && (app.wizard || app.prompts.length || document.activeElement?.matches('input, textarea'))) {
    toast('ok', `Вышла версия Bastion Terminal ${app.update.version} — обновить можно кнопкой слева внизу`, 9000);
  } else app.updateOpen = true;
  return u;
}

// At start the network may not be up yet: a few quiet attempts.
async function checkUpdateAtStart() {
  if (!app.info?.can_update || app.info.settings.NoUpdateCheck) return;
  for (const wait of [0, 30_000, 120_000]) {
    await new Promise((r) => setTimeout(r, wait));
    try {
      if (!app.update) await checkUpdate(true);
      return;
    } catch {
      /* the button in the settings shows the reason */
    }
  }
}

export function bootstrap() {
  applyLook();
  EventsOn('servers:changed', () => void refreshServers());
  EventsOn('server:state', (ev: StateEvent) => {
    const s = app.servers.find((x) => x.ID === ev.id);
    if (s) {
      s.state = ev.state;
      s.error = ev.error ?? '';
    }
    if (ev.state === 'connecting') {
      app.stages[ev.id] = [];
      delete app.routes[ev.id];
    }
    if (ev.state === 'idle' || ev.state === 'error') delete app.routes[ev.id];
    if (ev.state === 'error' && ev.error) toast('error', errLines(ev.error)?.msg ?? ev.error, 8000);
    if (ev.state === 'online') {
      void refreshServers();
    }
  });
  EventsOn('server:snapshot', (ev: SnapshotEvent) => {
    if (ev.error) {
      app.snapErrors[ev.id] = ev.error;
      return;
    }
    delete app.snapErrors[ev.id];
    live.snapshots = { ...live.snapshots, [ev.id]: ev.snapshot };
    live.history = { ...live.history, [ev.id]: ev.history };
  });
  EventsOn('prompt', (ev: Prompt) => {
    app.prompts.push(ev);
  });
  EventsOn('prompt:close', (id: string) => {
    const i = app.prompts.findIndex((p) => p.id === id);
    if (i >= 0) app.prompts.splice(i, 1);
  });
  EventsOn('info', (msg: string) => {
    app.infoLine = msg;
  });
  EventsOn('notice', (msg: string) => toast('ok', msg, 8000));
  EventsOn('server:stage', (ev: StageEvent) => {
    const list = app.stages[ev.id] ?? (app.stages[ev.id] = []);
    // Progress within one step replaces the step's line.
    if (list.length && list[list.length - 1].stage === ev.stage) list[list.length - 1] = ev;
    else list.push(ev);
  });
  EventsOn('server:drift', (ev: { id: string; paths: string[] }) => {
    const before = app.drift[ev.id]?.length ?? 0;
    app.drift[ev.id] = ev.paths ?? [];
    if ((ev.paths?.length ?? 0) > before) {
      const s = app.servers.find((x) => x.ID === ev.id);
      toast('warn', `${s?.Name ?? 'Сервер'}: важные настройки изменены не через Bastion Terminal — посмотрите «Безопасность → Изменения»`, 9000);
    }
  });
  EventsOn('server:vault', (ev: { id: string; closed: boolean }) => {
    app.vaultClosed[ev.id] = ev.closed;
  });
  EventsOn('server:route', (info: any) => {
    app.routes[info.server_id] = info;
  });
  Promise.all([refreshInfo(), refreshServers()])
    .then(() => (app.setup = !app.info?.settings?.SetupDone && app.servers.length === 0))
    .catch((e) => toast('error', String(e)))
    .finally(() => {
      app.ready = true;
      void checkUpdateAtStart();
    });
}

export { api };
export type { desktop };
