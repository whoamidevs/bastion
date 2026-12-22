<script lang="ts" module>
  import type { Group } from './Fields.svelte';
  import type { Snippet } from 'svelte';

  export type Item = Record<string, any>;
  export type Extra = { label: string; title?: string; icon?: any; confirm?: (i: Item) => string; show?: (i: Item) => boolean; run: (i: Item) => Promise<string> };
</script>

<script lang="ts">
  // A list of things Coolify keeps, with add, edit and delete: keys, storages,
  // tasks, networks. What differs between them comes in as properties.
  import { cf, listOf } from '../../lib/coolify';
  import { toast, errText } from '../../lib/state.svelte';
  import Fields, { initial, changes } from './Fields.svelte';
  import { Plus, Pencil, Trash2, RefreshCw } from 'lucide-svelte';

  let {
    server,
    path,
    createPath = path,
    createMethod = 'POST',
    about = '',
    addLabel = 'добавить',
    empty = 'Пока ничего нет.',
    keys = [],
    id = (i) => String(i.uuid ?? i.id),
    itemPath = (i) => `${path}/${encodeURIComponent(id(i))}`,
    name = (i) => i.name,
    sub = () => '',
    pill,
    fields,
    defaults = {},
    encode = (b) => b,
    canEdit = true,
    canDelete = () => true,
    deleteText = (i) => `Удалить «${name(i)}»?`,
    extras = [],
    details,
    detailsLabel = 'подробнее',
    tools,
    version = 0,
  }: {
    server: string;
    path: string;
    createPath?: string;
    createMethod?: string;
    about?: string;
    addLabel?: string;
    empty?: string;
    keys?: string[];
    id?: (i: Item) => string;
    itemPath?: (i: Item) => string;
    name?: (i: Item) => string;
    sub?: (i: Item) => string;
    pill?: (i: Item) => [string, string] | null;
    /** Form for a new thing (null) or an existing one; no form means no adding. */
    fields?: (i: Item | null, values: Item) => Group[];
    defaults?: Item;
    encode?: (body: Item, i: Item | null) => Item;
    canEdit?: boolean;
    canDelete?: (i: Item) => boolean;
    deleteText?: (i: Item) => string;
    extras?: Extra[];
    details?: Snippet<[Item]>;
    detailsLabel?: string;
    tools?: Snippet;
    /** Raise to make the list reload. */
    version?: number;
  } = $props();

  let items = $state<Item[] | null>(null);
  let err = $state('');
  let busy = $state(false);
  let form = $state<{ item: Item | null; was: Item; values: Item } | null>(null);
  let ask = $state<{ id: string; text: string; button: string; danger: boolean; run: () => Promise<unknown> } | null>(null);
  let open = $state('');

  const groups = $derived(form && fields ? fields(form.item, form.values) : []);
  const diff = $derived(form ? changes(groups, form.was, form.values) : {});
  const missing = $derived(form ? groups.flatMap((g) => g.fields).filter((f) => f.required && !String(form!.values[f.key] ?? '').trim()).map((f) => f.label) : []);

  async function load() {
    const p = path;
    busy = true;
    try {
      const r = listOf(await cf(server, 'GET', p), ...keys);
      if (p !== path) return;
      items = r;
      err = '';
    } catch (e) {
      if (p === path) err = errText(e);
    } finally {
      busy = false;
    }
  }
  $effect(() => {
    void path;
    void version;
    void load();
  });
  $effect(() => {
    void path;
    items = null;
    form = null;
    ask = null;
    open = '';
  });

  async function act(what: string | (() => Promise<string>), fn?: () => Promise<unknown>) {
    busy = true;
    try {
      let said = what;
      if (typeof said === 'function') said = await said();
      else await fn?.();
      // An action that has already said it all answers with nothing.
      if (said === '') return;
      toast('ok', said as string, 7000);
      form = null;
      ask = null;
      await load();
    } catch (e) {
      toast('error', errText(e), 12000);
    } finally {
      busy = false;
    }
  }
  function add() {
    if (form && !form.item) {
      form = null;
      return;
    }
    const init = initial(fields!(null, defaults), (k) => defaults[k]);
    form = { item: null, was: init, values: { ...init } };
  }
  function edit(i: Item) {
    if (form?.item && id(form.item) === id(i)) {
      form = null;
      return;
    }
    const init = initial(fields!(i, i), (k) => i[k]);
    form = { item: i, was: init, values: { ...init } };
  }
  function save() {
    if (!form) return;
    const f = form;
    if (f.item) return void act('Сохранено.', () => cf(server, 'PATCH', itemPath(f.item!), encode({ ...diff }, f.item)));
    // A new thing: everything that was filled in, not only what differs from
    // the defaults.
    const body: Item = {};
    for (const g of groups) for (const x of g.fields) {
      const v = f.values[x.key];
      if (v !== '' && v !== null && v !== undefined) body[x.key] = x.type === 'number' ? Number(v) : v;
    }
    void act('Добавлено.', () => cf(server, createMethod, createPath, encode(body, null)));
  }
  function extra(i: Item, x: Extra) {
    const run = () => act(() => x.run(i));
    if (x.confirm) ask = { id: id(i), text: x.confirm(i), button: x.label, danger: false, run };
    else void run();
  }
</script>

<div class="cf-bar">
  {#if about}<p class="muted about">{about}</p>{/if}
  <span class="grow"></span>
  {@render tools?.()}
  {#if fields}<button class="btn sm" onclick={add}><Plus size={13} /> {addLabel}</button>{/if}
  <button class="btn sm ghost icon" title="Обновить" onclick={load} disabled={busy}><RefreshCw size={13} class={busy ? 'spin' : ''} /></button>
</div>

{#if form && !form.item}<div class="cf-box pad">{@render editor()}</div>{/if}

{#if err}
  <p class="bad small selectable" style="white-space:pre-wrap">{err}</p>
{:else if !items}
  <div class="cf-spin"></div>
{:else if items.length === 0}
  <p class="muted">{empty}</p>
{:else}
  <div class="table-wrap">
    <table class="table compact">
      <tbody>
        {#each items as i (id(i))}
          {@const k = id(i)}
          {@const p = pill?.(i)}
          {@const s = sub(i)}
          <tr>
            <td><b>{name(i)}</b>{#if s}<div class="muted small mono sub">{s}</div>{/if}</td>
            <td class="cf-nowrap">{#if p}<span class="pill {p[0]}">{p[1]}</span>{/if}</td>
            <td class="cf-actions"><div class="cf-acts">
              {#each extras.filter((x) => !x.show || x.show(i)) as x}
                <button class="btn sm ghost" title={x.title} onclick={() => extra(i, x)} disabled={busy}>{#if x.icon}<x.icon size={13} />{/if} {x.label}</button>
              {/each}
              {#if details}<button class="btn sm ghost" class:active={open === k} onclick={() => (open = open === k ? '' : k)}>{detailsLabel}</button>{/if}
              {#if fields && canEdit}<button class="btn sm ghost icon" title="Изменить" onclick={() => edit(i)} disabled={busy}><Pencil size={13} /></button>{/if}
              {#if canDelete(i)}<button class="btn sm ghost icon" title="Удалить" onclick={() => (ask = ask?.id === k ? null : { id: k, text: deleteText(i), button: 'Удалить', danger: true, run: () => act('Удалено.', () => cf(server, 'DELETE', itemPath(i))) })} disabled={busy}><Trash2 size={13} /></button>{/if}
            </div></td>
          </tr>
          {#if ask?.id === k}
            <tr><td colspan="3"><div class="cf-confirm" class:calm={!ask.danger}><span>{ask.text}</span><button class="btn sm" onclick={() => (ask = null)}>Отмена</button><button class="btn sm {ask.danger ? 'danger' : 'primary'}" onclick={() => ask?.run()} disabled={busy}>{ask.button}</button></div></td></tr>
          {/if}
          {#if form?.item && id(form.item) === k}
            <tr><td colspan="3"><div class="cf-box pad">{@render editor()}</div></td></tr>
          {/if}
          {#if details && open === k}
            <tr><td colspan="3"><div class="cf-box pad">{@render details(i)}</div></td></tr>
          {/if}
        {/each}
      </tbody>
    </table>
  </div>
{/if}

{#snippet editor()}
  {#if form}
    <Fields {groups} bind:values={form.values} disabled={busy} />
    <div class="cf-bar" style="margin:12px 0 0">
      <span class="muted small grow">{missing.length ? `Заполните: ${missing.join(', ')}.` : ''}</span>
      <button class="btn sm" onclick={() => (form = null)} disabled={busy}>Отмена</button>
      <button class="btn sm primary" onclick={save} disabled={busy || missing.length > 0 || (!!form.item && Object.keys(diff).length === 0)}>{form.item ? 'Сохранить' : 'Добавить'}</button>
    </div>
  {/if}
{/snippet}

<style>
  .small {
    font-size: 12px;
  }
  .about {
    margin: 0;
    max-width: 720px;
  }
  .pad {
    padding: 12px;
  }
  .sub {
    overflow-wrap: anywhere;
  }
  .btn.active {
    color: var(--accent);
  }
</style>
