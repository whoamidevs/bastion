<script lang="ts">
  import type { desktop } from '../../wailsjs/go/models';
  import { app, toast, type Tab, errText } from '../lib/state.svelte';
  import { api, refreshServers } from '../lib/events';
  import { errLines } from '../lib/format';
  import Badge from './Badge.svelte';
  import { Plug, Unplug, Pencil, Star, Trash2, FileText } from 'lucide-svelte';

  let { server }: { server: desktop.ServerView } = $props();

  // The Docker tab appears once Docker is detected on the server (or was just installed).
  const tabs = $derived<{ id: Tab; label: string }[]>([
    { id: 'overview', label: 'Обзор' },
    { id: 'stats', label: 'Статистика' },
    { id: 'security', label: 'Безопасность' },
    { id: 'services', label: 'Сервисы' },
    ...(server.Env?.Docker ? [{ id: 'docker' as Tab, label: 'Docker' }] : []),
    ...(server.Env?.Coolify ? [{ id: 'coolify' as Tab, label: 'Coolify' }] : []),
    { id: 'logs', label: 'Логи' },
    { id: 'playbooks', label: 'Плейбуки' },
    { id: 'plugins', label: 'Плагины' },
    { id: 'files', label: 'Файлы' },
    { id: 'terminal', label: 'Терминал' },
    { id: 'journal', label: 'Журнал' },
  ]);

  let confirmDelete = $state(false);

  // In a narrow window the tabs do not all fit. The row then scrolls: with the
  // mouse wheel too, and its faded edge shows that there is more that way.
  let bar = $state<HTMLElement>();
  let more = $state({ left: false, right: false });
  function measure() {
    if (!bar) return;
    more = { left: bar.scrollLeft > 1, right: bar.scrollLeft + bar.clientWidth < bar.scrollWidth - 1 };
  }
  function wheel(e: WheelEvent) {
    if (!bar || bar.scrollWidth <= bar.clientWidth || Math.abs(e.deltaX) > Math.abs(e.deltaY)) return;
    e.preventDefault();
    bar.scrollLeft += e.deltaY;
  }
  $effect(() => {
    if (!bar) return;
    const ro = new ResizeObserver(measure);
    ro.observe(bar);
    return () => ro.disconnect();
  });
  // The chosen tab is never left out of sight.
  $effect(() => {
    void app.tab;
    void tabs.length;
    bar?.querySelector('.tab.active')?.scrollIntoView({ block: 'nearest', inline: 'nearest' });
    measure();
  });

  async function connect() {
    try {
      await api.Connect(server.ID);
    } catch (e) {
      toast('error', errText(e));
    }
  }
  async function disconnect() {
    await api.Disconnect(server.ID);
    await refreshServers();
  }
  async function del() {
    try {
      await api.DeleteServer(server.ID);
      toast('ok', `Удалён ${server.Name}`);
      confirmDelete = false;
    } catch (e) {
      toast('error', errText(e));
    }
  }
  async function report() {
    try {
      const p = await api.SavePDFReport(server.ID);
      toast('ok', `PDF-отчёт сохранён: ${p}`, 8000);
    } catch (e) {
      toast('error', errText(e));
    }
  }
</script>

<header style="--wails-draggable: drag">
  <div class="ident">
    <h1>{server.Name}</h1>
    <span class="addr mono muted">{server.User}@{server.Host}:{server.Port}</span>
    <Badge route={server.route_kind} />
    <Badge state={server.state} />
    {#if server.uses_tor && app.routes[server.ID]?.seen_ip}<span class="pill violet" title="Адрес, под которым вас видит сервер: это выходной узел Tor, а не ваш адрес">сервер видит {app.routes[server.ID].seen_ip}</span>{/if}
  </div>
  <div class="actions" style="--wails-draggable: no-drag">
    {#if server.state === 'online'}
      <button class="btn sm" onclick={disconnect}><Unplug size={14} /> Отключить</button>
    {:else}
      <button class="btn sm primary" onclick={connect} disabled={server.state === 'connecting'}><Plug size={14} /> Подключить</button>
    {/if}
    <button class="btn sm ghost" title="PDF-отчёт о безопасности" onclick={report}><FileText size={14} /></button>
    <button class="btn sm ghost" title="В избранное" onclick={() => api.ToggleFavorite(server.ID)}><Star size={14} fill={server.Fav ? 'currentColor' : 'none'} /></button>
    <button class="btn sm ghost" title="Изменить" onclick={() => (app.wizard = { edit: server })}><Pencil size={14} /></button>
    <button class="btn sm ghost" title="Удалить" onclick={() => (confirmDelete = true)}><Trash2 size={14} /></button>
  </div>
</header>
<nav class="tabs" class:more-left={more.left} class:more-right={more.right} bind:this={bar} onscroll={measure} onwheel={wheel}>
  {#each tabs as t}
    <button class="tab" class:active={app.tab === t.id} onclick={() => (app.tab = t.id)}>{t.label}</button>
  {/each}
  {#if server.error && server.state !== 'online'}
    <span class="err bad" title={server.error}>✖ {errLines(server.error)?.msg}</span>
  {/if}
</nav>

{#if confirmDelete}
  <div class="confirm fade-in">
    <span>Удалить <b>{server.Name}</b> из списка? Файлы ключей и журнал останутся.</span>
    <button class="btn sm" onclick={() => (confirmDelete = false)}>Отмена</button>
    <button class="btn sm danger" onclick={del}>Удалить</button>
  </div>
{/if}

<style>
  header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 16px;
    padding: 8px 22px;
    min-height: var(--topbar-h);
    border-bottom: 1px solid var(--border);
    background: var(--bg-1);
  }
  .ident {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 6px 10px;
    min-width: 0;
  }
  .ident h1 {
    white-space: nowrap;
  }
  .addr {
    font-size: 12px;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    max-width: min(320px, 40vw);
  }
  .actions {
    display: flex;
    gap: 4px;
    flex: none;
  }
  .tabs {
    display: flex;
    align-items: center;
    gap: 2px;
    padding: 0 16px;
    border-bottom: 1px solid var(--border);
    background: var(--bg-1);
    overflow-x: auto;
    scrollbar-width: none;
    min-width: 0;
    --fade-l: #000;
    --fade-r: #000;
    mask-image: linear-gradient(to right, var(--fade-l), #000 36px, #000 calc(100% - 36px), var(--fade-r));
  }
  .tabs.more-left {
    --fade-l: transparent;
  }
  .tabs.more-right {
    --fade-r: transparent;
  }
  .tab {
    padding: 10px 12px;
    flex: none;
    white-space: nowrap;
    color: var(--text-3);
    font-weight: 500;
    position: relative;
    transition: color 0.12s;
  }
  .tab::after {
    content: '';
    position: absolute;
    inset: auto 0 0;
    height: 2px;
    background: var(--accent);
    transform: scaleX(0);
    transition: transform 0.2s var(--ease);
  }
  .tab:hover {
    color: var(--text);
  }
  .tab.active {
    color: var(--accent);
  }
  .tab.active::after {
    transform: none;
  }
  @media (max-width: 1120px) {
    .tab {
      padding: 10px 8px;
    }
  }
  .err {
    margin-left: auto;
    font-size: 12px;
    max-width: 50%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .confirm {
    display: flex;
    align-items: center;
    gap: 10px;
    margin: 12px 22px 0;
    padding: 10px 14px;
    border: 1px solid var(--rose);
    border-radius: var(--radius);
    background: var(--rose-bg);
  }
  .confirm span {
    flex: 1;
  }
</style>
