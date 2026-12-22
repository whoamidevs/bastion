<script lang="ts">
  // One page of settings: reads an object from Coolify, shows its fields and
  // sends back only what was changed.
  import { cf } from '../../lib/coolify';
  import { toast, errText } from '../../lib/state.svelte';
  import Fields, { initial, changes, type Group } from './Fields.svelte';

  let {
    server,
    path,
    savePath = path,
    method = 'PATCH',
    groups,
    read = (o, k) => o[k] ?? o.settings?.[k],
    encode = (b) => b,
    saved = 'Сохранено.',
    note = '',
    onsaved,
  }: {
    server: string;
    path: string;
    savePath?: string;
    method?: string;
    groups: (o: Record<string, any>) => Group[];
    read?: (o: Record<string, any>, key: string) => unknown;
    encode?: (body: Record<string, any>) => Record<string, any>;
    saved?: string;
    note?: string;
    onsaved?: () => void;
  } = $props();

  let obj = $state<Record<string, any> | null>(null);
  let err = $state('');
  let was = $state<Record<string, any>>({});
  let values = $state<Record<string, any>>({});
  let saving = $state(false);
  const shown = $derived(obj ? groups(obj) : []);
  const diff = $derived(changes(shown, was, values));
  const count = $derived(Object.keys(diff).length);

  async function load() {
    const p = path;
    try {
      const o = (await cf<Record<string, any>>(server, 'GET', p)) ?? {};
      if (p !== path) return;
      const init = initial(groups(o), (k) => read(o, k));
      was = init;
      values = { ...init };
      obj = o;
      err = '';
    } catch (e) {
      if (p === path) err = errText(e);
    }
  }
  $effect(() => {
    void path;
    obj = null;
    err = '';
    void load();
  });

  async function save() {
    saving = true;
    try {
      await cf(server, method, savePath, encode({ ...diff }));
      toast('ok', saved, 7000);
      await load();
      onsaved?.();
    } catch (e) {
      toast('error', errText(e), 12000);
    } finally {
      saving = false;
    }
  }
</script>

{#if err}
  <p class="bad small selectable" style="white-space:pre-wrap">{err}</p>
  <button class="btn sm" onclick={load}>Повторить</button>
{:else if !obj}
  <div class="cf-spin"></div>
{:else}
  <Fields groups={shown} bind:values disabled={saving} />
  {#if note}<p class="cf-note">{note}</p>{/if}
  <div class="cf-bar save">
    <span class="muted small grow">{count ? `Изменено полей: ${count}` : 'Изменений нет.'}</span>
    <button class="btn sm" onclick={() => (values = { ...was })} disabled={!count || saving}>Вернуть как было</button>
    <button class="btn sm primary" onclick={save} disabled={!count || saving}>{saving ? 'Сохраняю…' : 'Сохранить'}</button>
  </div>
{/if}

<style>
  .small {
    font-size: 12px;
  }
  .save {
    margin: 16px 0 0;
    padding-top: 10px;
    border-top: 1px solid var(--border);
  }
</style>
