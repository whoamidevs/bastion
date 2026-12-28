// A cleanup outlives its tab: it takes minutes, and the user may open another
// tab or server meanwhile and come back for the result.
import type { desktop } from '../../wailsjs/go/models';
import { app, errText, toast } from './state.svelte';
import { bytes } from './format';

/** By server for the Docker cleanup, by "<server>/all" for the whole server. */
export const cleanups = $state<Record<string, { busy: boolean; result?: desktop.CleanupResult }>>({});

/** shown() is called at the end and says whether the user sees the result on the tab. */
export async function startCleanup(id: string, key: string, tab: string, run: () => Promise<desktop.CleanupResult>, shown: () => boolean) {
  if (cleanups[key]?.busy) return;
  cleanups[key] = { busy: true };
  const name = app.servers.find((s) => s.ID === id)?.Name ?? 'Сервер';
  try {
    const result = await run();
    cleanups[key] = { busy: false, result };
    if (!shown()) toast(result.errors.length ? 'warn' : 'ok', `${name}: очистка закончена, освободилось ${bytes(result.freed)}${result.errors.length ? `. Удалилось не всё, подробности во вкладке «${tab}»` : ''}`, 9000);
  } catch (e) {
    delete cleanups[key];
    toast('error', `${name}: ${errText(e)}`, 12000);
    shown();
  }
}
