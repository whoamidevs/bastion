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
  return { st, load };
}
