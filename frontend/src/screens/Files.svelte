<script lang="ts">
  import type { desktop } from '../../wailsjs/go/models';
  import { EventsOn } from '../../wailsjs/runtime/runtime';
  import { api } from '../lib/events';
  import { toast, errText } from '../lib/state.svelte';
  import { bytes, time } from '../lib/format';
  import Waiting from '../components/Waiting.svelte';
  import { onDestroy } from 'svelte';
  import { Folder, FolderOpen, File as FileIcon, Link2, ArrowUp, RefreshCw, FolderPlus, Upload, Download, Trash2, Pencil, Save, Eye, EyeOff, Home, X } from 'lucide-svelte';

  let { server }: { server: desktop.ServerView } = $props();

  type Entry = { name: string; path: string; size: number; is_dir: boolean; is_link: boolean; perms: string; mod_time: string };
  type Listing = { path: string; parent: string; home: string; entries: Entry[] };
  type Content = { path: string; text: string; size: number; truncated: boolean; binary: boolean; perms: string };

  let listing = $state<Listing | null>(null);
  let pathInput = $state('');
  let showHidden = $state(false);
  let busy = $state(false);
  let error = $state('');
  let selected = $state<Entry | null>(null);
  let content = $state<Content | null>(null);
  let draft = $state('');
  let dirty = $derived(content != null && !content.binary && draft !== content.text);
  let newDir = $state<string | null>(null);
  let renaming = $state<{ entry: Entry; name: string } | null>(null);
  let confirmDel = $state<Entry | null>(null);
  let transfer = $state<{ kind: string; path: string; done: number; total: number } | null>(null);

  const visible = $derived((listing?.entries ?? []).filter((e) => showHidden || !e.name.startsWith('.')));
  const crumbs = $derived.by(() => {
    const p = listing?.path ?? '';
    const parts = p.split('/').filter(Boolean);
    const out: { name: string; path: string }[] = [{ name: '/', path: '/' }];
    let acc = '';
    for (const part of parts) {
      acc += '/' + part;
      out.push({ name: part, path: acc });
    }
    return out;
  });

  let loadSeq = 0;
  async function load(dir: string) {
    const seq = ++loadSeq;
    busy = true;
    error = '';
    try {
      const l = (await api.ListDir(server.ID, dir)) as any;
      if (seq !== loadSeq) return; // a newer navigation won
      if (l && !l.entries) l.entries = [];
      listing = l;
      pathInput = listing?.path ?? dir;
      selected = null;
      content = null;
    } catch (e) {
      if (seq === loadSeq) error = errText(e);
    } finally {
      if (seq === loadSeq) busy = false;
    }
  }

  async function open(e: Entry) {
    if (e.is_dir) {
      if (busy) return;
      await load(e.path);
      return;
    }
    selected = e;
    content = null;
    try {
      content = (await api.ReadFile(server.ID, e.path)) as any;
      draft = content?.text ?? '';
    } catch (err) {
      toast('error', errText(err));
    }
  }

  async function save() {
    if (!content) return;
    busy = true;
    try {
      await api.WriteFile(server.ID, content.path, draft);
      content = { ...content, text: draft };
      toast('ok', `Сохранено: ${content.path}`);
      await refreshKeep();
    } catch (e) {
      toast('error', errText(e));
    } finally {
      busy = false;
    }
  }

  async function refreshKeep() {
    const keep = selected;
    const c = content;
    const d = draft;
    await load(listing?.path ?? '');
    if (keep) {
      selected = keep;
      content = c;
      draft = d;
    }
  }

  async function mkdir() {
    if (!newDir?.trim() || !listing) return;
    try {
      await api.MakeDir(server.ID, listing.path.replace(/\/$/, '') + '/' + newDir.trim());
      newDir = null;
      await load(listing.path);
    } catch (e) {
      toast('error', errText(e));
    }
  }

  async function rename() {
    if (!renaming || !listing) return;
    const to = listing.path.replace(/\/$/, '') + '/' + renaming.name.trim();
    try {
      await api.RenamePath(server.ID, renaming.entry.path, to);
      renaming = null;
      await load(listing.path);
    } catch (e) {
      toast('error', errText(e));
    }
  }

  async function del(e: Entry, recursive: boolean) {
    try {
      await api.DeletePath(server.ID, e.path, recursive);
      confirmDel = null;
      toast('ok', `Удалено: ${e.name}`);
      await load(listing?.path ?? '');
    } catch (err) {
      toast('error', errText(err));
    }
  }

  async function download(e: Entry) {
    try {
      const local = await api.DownloadFile(server.ID, e.path, '');
      if (local) toast('ok', `Скачано в ${local}`, 8000);
    } catch (err) {
      toast('error', errText(err));
    }
  }

  async function upload() {
    if (!listing) return;
    try {
      const remote = await api.UploadFile(server.ID, listing.path, '');
      if (remote) {
        toast('ok', `Загружено: ${remote}`);
        await load(listing.path);
      }
    } catch (err) {
      toast('error', errText(err));
    }
  }

  function go(ev: Event) {
    ev.preventDefault();
    void load(pathInput);
  }

  const off = EventsOn('sftp:progress', (ev: any) => {
    if (ev.server_id !== server.ID) return;
    if (ev.finished) {
      transfer = null;
      if (ev.error) toast('error', `Передача ${ev.path} не удалась: ${ev.error}`);
      return;
    }
    transfer = { kind: ev.kind, path: ev.path, done: ev.done, total: ev.total };
  });
  onDestroy(off);

  $effect(() => {
    if (server.state === 'online' && !listing && !busy && !error) void load('');
    if (server.state !== 'online') {
      listing = null;
      selected = null;
      content = null;
    }
  });
</script>

{#if server.state !== 'online'}
  <Waiting {server} text="Файлы откроются, когда сервер будет подключён." />
{:else}
  <div class="files fade-in" class:split={selected}>
    <div class="browser card">
      <div class="toolbar">
        <button class="btn sm ghost" title="В домашнюю папку" onclick={() => load(listing?.home ?? '')}><Home size={14} /></button>
        <button class="btn sm ghost" title="На уровень выше" onclick={() => load(listing?.parent ?? '/')} disabled={!listing || listing.path === '/'}><ArrowUp size={14} /></button>
        <form class="pathform" onsubmit={go}>
          <input class="mono" bind:value={pathInput} placeholder="/путь/к/папке" spellcheck="false" />
        </form>
        <button class="btn sm ghost" title="Обновить" onclick={() => load(listing?.path ?? '')}><RefreshCw size={14} class={busy ? 'spin' : ''} /></button>
        <button class="btn sm ghost" title={showHidden ? 'Скрыть скрытые файлы' : 'Показать скрытые файлы'} onclick={() => (showHidden = !showHidden)}>{#if showHidden}<EyeOff size={14} />{:else}<Eye size={14} />{/if}</button>
        <button class="btn sm" onclick={() => (newDir = newDir === null ? '' : null)}><FolderPlus size={14} /> Папка</button>
        <button class="btn sm primary" onclick={upload}><Upload size={14} /> Загрузить файл</button>
      </div>
      <div class="crumbs">
        {#each crumbs as c, i}
          {#if i > 0}<span class="dim">/</span>{/if}
          <button class="crumb" class:current={c.path === listing?.path} onclick={() => load(c.path)}>{c.name}</button>
        {/each}
        {#if busy}<span class="muted small count">открываю…</span>{:else if listing}<span class="muted small count">{visible.length} из {listing.entries?.length ?? 0}</span>{/if}
      </div>
      {#if newDir !== null}
        <form class="inline" onsubmit={(e) => { e.preventDefault(); void mkdir(); }}>
          <span>Новая папка в <span class="mono">{listing?.path}</span>:</span>
          <input class="mono" bind:value={newDir} placeholder="имя" />
          <button class="btn sm primary" type="submit">Создать</button>
          <button class="btn sm" type="button" onclick={() => (newDir = null)}>Отмена</button>
        </form>
      {/if}
      {#if transfer}
        <div class="transfer">
          <span>{transfer.kind === 'upload' ? 'Загружаю' : 'Скачиваю'} <span class="mono">{transfer.path}</span> · {bytes(transfer.done)} / {bytes(transfer.total)}</span>
          <div class="track"><div class="bar" style="width:{transfer.total ? (transfer.done / transfer.total) * 100 : 0}%"></div></div>
        </div>
      {/if}
      {#if error}
        <div class="empty"><p class="bad">{error}</p><button class="btn" onclick={() => load(listing?.home ?? '/')}>В домашнюю папку</button></div>
      {:else if !listing}
        <div class="empty"><p class="muted">Открываю папку…</p></div>
      {:else}
        <div class="table-wrap" class:dimmed={busy}>
          <table class="table compact ftable">
            <colgroup><col /><col style="width:90px" /><col style="width:128px" /><col style="width:104px" /><col style="width:110px" /></colgroup>
            <thead><tr><th>Имя</th><th class="num">Размер</th><th>Изменён</th><th>Права</th><th></th></tr></thead>
            <tbody>
              {#if listing.path !== '/'}
                <tr class="frow" onclick={() => load(listing!.parent)}><td class="namecell"><div class="name"><Folder size={14} class="ico dim" /> <span class="muted">..</span></div></td><td></td><td></td><td></td><td></td></tr>
              {/if}
              {#each visible as e (e.path)}
                <tr class="frow" class:active={selected?.path === e.path} onclick={() => open(e)}>
                  <td class="namecell"><div class="name">
                    {#if e.is_dir}<FolderOpen size={14} class="ico accent" />{:else if e.is_link}<Link2 size={14} class="ico violet" />{:else}<FileIcon size={14} class="ico" />{/if}
                    {#if renaming?.entry.path === e.path}
                      <!-- svelte-ignore a11y_click_events_have_key_events a11y_no_noninteractive_element_interactions -->
                      <form class="inline" onsubmit={(ev) => { ev.preventDefault(); void rename(); }} onclick={(ev) => ev.stopPropagation()}>
                        <input class="mono" bind:value={renaming.name} />
                        <button class="btn sm primary" type="submit">Ок</button>
                        <button class="btn sm" type="button" onclick={() => (renaming = null)}>Отмена</button>
                      </form>
                    {:else}
                      <span class:bold={e.is_dir}>{e.name}</span>
                    {/if}
                  </div></td>
                  <td class="num mono muted" title={e.is_dir ? 'Размер папки не считается: через Tor это долго' : `${e.size} байт`}>{e.is_dir ? '—' : bytes(e.size)}</td>
                  <td class="muted nowrap">{time(e.mod_time, true)}</td>
                  <td class="mono dim">{e.perms}</td>
                  <td class="acts" onclick={(ev) => ev.stopPropagation()}>
                    {#if !e.is_dir}<button class="btn sm ghost" title="Скачать" onclick={() => download(e)}><Download size={13} /></button>{/if}
                    <button class="btn sm ghost" title="Переименовать" onclick={() => (renaming = { entry: e, name: e.name })}><Pencil size={13} /></button>
                    <button class="btn sm ghost" title="Удалить" onclick={() => (confirmDel = e)}><Trash2 size={13} /></button>
                  </td>
                </tr>
                {#if confirmDel?.path === e.path}
                  <tr><td colspan="5">
                    <div class="confirm">
                      <span>Удалить <b>{e.name}</b>{e.is_dir ? ' со всем содержимым' : ''}? Это нельзя отменить.</span>
                      <button class="btn sm" onclick={() => (confirmDel = null)}>Отмена</button>
                      <button class="btn sm danger" onclick={() => del(e, e.is_dir)}>Удалить</button>
                    </div>
                  </td></tr>
                {/if}
              {:else}
                <tr><td colspan="5" class="muted">Папка пуста{#if !showHidden && (listing.entries?.length ?? 0)} (скрытые файлы спрятаны){/if}</td></tr>
              {/each}
            </tbody>
          </table>
        </div>
      {/if}
    </div>

    {#if selected}
      <div class="viewer card">
        <div class="vhead">
          <div class="grow">
            <b class="mono">{selected.name}</b>
            <span class="muted small">{bytes(selected.size)} · {content?.perms ?? selected.perms}{#if content?.truncated} · показаны первые 512 КБ{/if}</span>
          </div>
          {#if content && !content.binary && !content.truncated}
            <button class="btn sm primary" onclick={save} disabled={!dirty || busy}><Save size={14} /> Сохранить</button>
          {/if}
          <button class="btn sm ghost" title="Скачать" onclick={() => download(selected!)}><Download size={14} /></button>
          <button class="btn sm ghost" title="Закрыть" onclick={() => { selected = null; content = null; }}><X size={14} /></button>
        </div>
        {#if !content}
          <p class="muted">Читаю файл…</p>
        {:else if content.binary}
          <div class="empty"><p class="muted">Это не текстовый файл. Его можно скачать, но не посмотреть здесь.</p></div>
        {:else}
          <textarea class="mono editor" bind:value={draft} spellcheck="false" readonly={content.truncated}></textarea>
          {#if content.truncated}<p class="warn small">Файл большой, редактирование отключено, чтобы не обрезать его. Скачайте и правьте локально.</p>{/if}
          {#if dirty}<p class="warn small">Есть несохранённые изменения. Файл перезапишется целиком, права сохранятся.</p>{/if}
        {/if}
      </div>
    {/if}
  </div>
{/if}

<style>
  .dimmed {
    opacity: 0.5;
    pointer-events: none;
    transition: opacity 0.2s;
  }
  :global(.spin) {
    animation: spin 0.9s linear infinite;
  }
  @keyframes spin {
    to {
      transform: rotate(360deg);
    }
  }
  .files {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 14px;
    align-items: start;
  }
  .files.split {
    grid-template-columns: minmax(0, 3fr) minmax(0, 2fr);
  }
  @media (max-width: 1100px) {
    .files.split {
      grid-template-columns: 1fr;
    }
  }
  .toolbar {
    display: flex;
    align-items: center;
    gap: 6px;
    flex-wrap: wrap;
  }
  .pathform {
    flex: 1 1 240px;
    min-width: 0;
  }
  .pathform input {
    width: 100%;
    font-size: 12.5px;
    padding: 5px 9px;
  }
  .crumbs {
    display: flex;
    align-items: center;
    gap: 4px;
    flex-wrap: wrap;
    margin: 10px 0 8px;
    font-size: 12.5px;
  }
  .crumb {
    padding: 1px 4px;
    border-radius: 4px;
    color: var(--text-2);
  }
  .crumb:hover {
    background: var(--bg-hover);
  }
  .crumb.current {
    color: var(--accent);
    font-weight: 600;
  }
  .count {
    margin-left: auto;
  }
  .inline {
    display: flex;
    align-items: center;
    gap: 8px;
    margin: 6px 0 10px;
    flex-wrap: wrap;
  }
  .inline input {
    padding: 4px 8px;
    font-size: 12.5px;
  }
  .transfer {
    margin: 6px 0 10px;
    font-size: 12.5px;
  }
  .track {
    height: 6px;
    border-radius: 999px;
    background: var(--bg-3);
    overflow: hidden;
    margin-top: 6px;
  }
  .bar {
    height: 100%;
    background: var(--accent);
    transition: width 0.2s;
  }
  .frow {
    cursor: pointer;
  }
  .frow:hover td {
    background: var(--bg-hover);
  }
  .frow.active td {
    background: var(--bg-3);
  }
  .ftable {
    table-layout: fixed; /* fixed columns: the name column gets the slack and truncates */
    min-width: 640px; /* below this the wrapper scrolls instead of crushing the name column */
  }
  .namecell {
    overflow: hidden;
  }
  .name {
    display: flex;
    align-items: center;
    gap: 7px;
    min-width: 0;
  }
  .name > span {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .name > .inline {
    flex: 1;
    margin: 0;
  }
  td.num,
  td.nowrap,
  td.dim,
  td.acts {
    white-space: nowrap;
  }
  .name :global(.ico) {
    flex: none;
    color: var(--text-3);
  }
  .name :global(.ico.accent) {
    color: var(--accent);
  }
  .name :global(.ico.violet) {
    color: var(--violet);
  }
  .bold {
    font-weight: 600;
  }
  .num {
    text-align: right;
    white-space: nowrap;
  }
  .nowrap {
    white-space: nowrap;
  }
  .acts {
    white-space: nowrap;
    text-align: right;
  }
  .acts .btn {
    padding: 2px 5px;
    opacity: 0.55;
  }
  .frow:hover .acts .btn {
    opacity: 1;
  }
  .confirm {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 8px 10px;
    border: 1px solid var(--rose);
    border-radius: var(--radius-s);
    background: var(--rose-bg);
  }
  .confirm span {
    flex: 1;
  }
  .viewer {
    position: sticky;
    top: 0;
    display: flex;
    flex-direction: column;
    max-height: calc(100vh - var(--topbar-h) - 100px);
  }
  .vhead {
    display: flex;
    align-items: center;
    gap: 6px;
    margin-bottom: 10px;
  }
  .vhead .small {
    display: block;
    font-size: 11.5px;
  }
  .editor {
    flex: 1;
    min-height: 320px;
    width: 100%;
    resize: vertical;
    font-size: 12px;
    line-height: 1.45;
    white-space: pre;
    overflow: auto;
    tab-size: 4;
  }
  .small {
    font-size: 12px;
    margin-top: 8px;
  }
</style>
