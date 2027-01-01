import { untrack } from 'svelte';
import { errText } from './state.svelte';

/** Reactive loader for a one-shot backend call: data, busy flag and error text. */
export function createLoader<T>(fn: () => Promise<T>) {
  const st = $state({ data: null as T | null, busy: false, error: '' });
  async function load() {
    st.busy = true;
    st.error = '';
    try {
      st.data = await fn();
    } catch (e) {
      st.error = errText(e);
    } finally {
      st.busy = false;
    }
  }
  // One request per opening or reconnection. Without this an error or an empty
  // answer would be asked for again at once, and again, without end.
  let asked = false;
  /** Call in an $effect: loads the data when the server is online and it is not here yet. */
  function auto(online: boolean) {
    if (!online) asked = false;
    else if (!asked) {
      asked = true;
      if (!untrack(() => st.data)) void untrack(load);
    }
  }
  return { st, load, auto };
}
