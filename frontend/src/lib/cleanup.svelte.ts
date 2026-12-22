// "Очистка места" outlives the Docker tab: it takes minutes, and the user may
// open another tab or server meanwhile and come back for the result.
import type { desktop } from '../../wailsjs/go/models';
import * as api from '../../wailsjs/go/desktop/App';
import { app, errText, toast } from './state.svelte';
import { bytes } from './format';

export const cleanups = $state<Record<string, { busy: boolean; result?: desktop.CleanupResult }>>({});

/** shown() is called at the end and says whether the user sees the result on the tab. */
export async function startCleanup(id: string, req: desktop.CleanupRequest, shown: () => boolean) {
  if (cleanups[id]?.busy) return;
  cleanups[id] = { busy: true };
  const name = app.servers.find((s) => s.ID === id)?.Name ?? 'Сервер';
  try {
    const result = await api.DockerCleanup(id, req);
    cleanups[id] = { busy: false, result };
    if (!shown()) toast(result.errors.length ? 'warn' : 'ok', `${name}: очистка закончена, освободилось ${bytes(result.freed)}${result.errors.length ? '. Удалилось не всё, подробности во вкладке Docker' : ''}`, 9000);
  } catch (e) {
    delete cleanups[id];
    toast('error', `${name}: ${errText(e)}`, 12000);
    shown();
  }
}
