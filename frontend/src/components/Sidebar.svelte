<script lang="ts">
  import { app, openServer, setTheme, openKeys } from '../lib/state.svelte';
  import { scoreClass } from '../lib/format';
  import { glide } from '../lib/motion';
  import Badge from './Badge.svelte';
  import { Plus, Settings, Search, Star, Shield, Sun, Moon, ShieldCheck, KeyRound, Download } from 'lucide-svelte';

  const filtered = $derived.by(() => {
    const q = app.filter.trim().toLowerCase();
    const list = q
      ? app.servers.filter((s) => `${s.Name} ${s.Host} ${s.User} ${s.Group} ${(s.Tags ?? []).join(' ')}`.toLowerCase().includes(q))
      : app.servers;
    const groups = new Map<string, typeof list>();
    for (const s of list) {
      const g = s.Group || '';
      if (!groups.has(g)) groups.set(g, []);
      groups.get(g)!.push(s);
    }
    return [...groups.entries()].sort((a, b) => (a[0] === '' ? 1 : b[0] === '' ? -1 : a[0].localeCompare(b[0])));
  });

  const online = $derived(app.servers.filter((s) => s.state === 'online').length);
</script>

<aside>
  <div class="brand" style="--wails-draggable: drag">
    <span class="logo"><Shield size={18} strokeWidth={2.4} /></span>
    <span class="name">Bastion Terminal</span>
    <span class="ver muted">{app.info?.version ?? ''}</span>
    {#if app.info?.settings?.TorOnly}<span class="toronly" title="Включён режим «Только через Tor»: Bastion Terminal не выходит в сеть мимо Tor"><ShieldCheck size={11} strokeWidth={2.6} /> Tor</span>{/if}
  </div>

  <div class="search">
    <Search size={14} />
    <input placeholder="Поиск серверов" bind:value={app.filter} />
  </div>

  <nav class="list" use:glide={'row'}>
    {#if app.servers.length === 0}
      <div class="hint muted">Серверов пока нет</div>
    {/if}
    {#each filtered as [group, servers] (group)}
      {#if group || filtered.length > 1}
        <div class="group">{group || 'без группы'}</div>
      {/if}
      {#each servers as s (s.ID)}
        <button class="item" class:active={app.view === 'server' && app.selected === s.ID} onclick={() => openServer(s.ID)}>
          <span class="status {s.state}"></span>
          <span class="meta">
            <span class="title">
              {#if s.Fav}<Star size={11} class="star" />{/if}
              {s.Name}
            </span>
            <span class="sub muted">{s.User}@{s.Host}</span>
          </span>
          <span class="right">
            <Badge route={s.route_kind} />
            {#if s.LastScore > 0}
              <span class="score {scoreClass(s.LastScore)}">{s.LastScore}</span>
            {/if}
          </span>
        </button>
      {/each}
    {/each}
  </nav>

  {#if app.update}
    <button class="update" onclick={() => (app.updateOpen = true)}><Download size={14} /> Вышла версия {app.update.version}</button>
  {/if}
  <div class="foot">
    <button class="btn primary grow" onclick={() => (app.wizard = {})}><Plus size={15} /> Сервер</button>
    <button class="btn icon" title="Тема" onclick={() => setTheme(app.theme === 'dark' ? 'light' : 'dark')}>
      {#if app.theme === 'dark'}<Sun size={15} />{:else}<Moon size={15} />{/if}
    </button>
    <button class="btn icon" class:active={app.view === 'keys'} title="SSH-ключи: какие есть и на каких серверах" onclick={() => openKeys()}><KeyRound size={15} /></button>
    <button class="btn icon" class:active={app.view === 'settings'} title="Настройки" onclick={() => (app.view = 'settings')}><Settings size={15} /></button>
  </div>
  <div class="statusline muted">{online} из {app.servers.length} онлайн</div>
</aside>

<style>
  aside {
    display: flex;
    flex-direction: column;
    height: 100vh;
    background: var(--bg-1);
    border-right: 1px solid var(--border);
    min-width: 0;
    contain: layout paint; /* live updates here do not re-lay out the main pane */
  }
  .brand {
    display: flex;
    align-items: center;
    gap: 9px;
    padding: 18px 12px 10px 16px;
  }
  :global(html[data-os='mac']) .brand {
    padding-left: 84px; /* room for the macOS traffic lights */
    height: var(--topbar-h);
  }
  .toronly {
    margin-left: auto;
    flex: none;
    display: inline-flex;
    align-items: center;
    gap: 3px;
    font-size: 10.5px;
    font-weight: 600;
    padding: 2px 7px;
    border-radius: 999px;
    color: var(--violet);
    background: var(--violet-bg);
    white-space: nowrap;
  }
  .logo {
    flex: none;
    display: inline-flex;
    color: var(--accent);
  }
  .name {
    font-weight: 700;
    letter-spacing: 0.02em;
    line-height: 1.15; /* two lines next to the traffic lights and the Tor mark */
  }
  .ver {
    font-size: 11px;
    margin-left: auto;
  }
  .search {
    display: flex;
    align-items: center;
    gap: 8px;
    margin: 6px 12px 8px;
    padding: 0 10px;
    border: 1px solid var(--border);
    border-radius: var(--radius-s);
    background: var(--bg);
    color: var(--text-3);
  }
  .search > :global(svg) {
    flex: none;
  }
  .search input {
    min-width: 0;
    border: 0;
    background: transparent;
    padding: 7px 0;
    flex: 1;
    box-shadow: none;
  }
  .list {
    flex: 1;
    overflow: auto;
    padding: 4px 8px 8px;
  }
  .group {
    font-size: 10.5px;
    text-transform: uppercase;
    letter-spacing: 0.1em;
    color: var(--text-4);
    padding: 12px 10px 6px;
    font-weight: 600;
  }
  .item {
    width: 100%;
    display: grid;
    grid-template-columns: 10px 1fr auto;
    align-items: center;
    gap: 10px;
    padding: 8px 10px;
    border-radius: var(--radius-s);
    text-align: left;
    transition: background 0.12s var(--ease);
  }
  .item:hover {
    background: var(--bg-hover);
  }
  .item.active {
    background: none; /* drawn by the highlight that glides here */
  }
  .status {
    width: 8px;
    height: 8px;
    border-radius: 50%;
    background: var(--text-4);
    box-shadow: 0 0 0 2px var(--bg-1);
  }
  .status.online {
    background: var(--mint);
    box-shadow: 0 0 0 2px var(--bg-1), 0 0 10px var(--mint);
  }
  .status.connecting {
    background: var(--amber);
    animation: pulse 1.2s infinite;
  }
  .status.error,
  .status.offline {
    background: var(--rose);
  }
  .meta {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .title {
    font-weight: 600;
    display: flex;
    align-items: center;
    gap: 5px;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .title :global(.star) {
    color: var(--amber);
    flex: none;
  }
  .sub {
    font-size: 11.5px;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .right {
    display: flex;
    align-items: center;
    gap: 6px;
    flex: none;
  }
  @media (max-width: 1180px) {
    .right :global(.pill .lbl),
    .ver {
      display: none;
    }
  }
  .score {
    font-size: 11px;
    font-weight: 700;
    padding: 1px 6px;
    border-radius: 6px;
    font-family: var(--font-mono);
  }
  .score.mint {
    background: var(--mint-bg);
    color: var(--mint);
  }
  .score.amber {
    background: var(--amber-bg);
    color: var(--amber);
  }
  .score.rose {
    background: var(--rose-bg);
    color: var(--rose);
  }
  .hint {
    padding: 20px 12px;
    text-align: center;
    font-size: 12.5px;
  }
  .update {
    display: flex;
    align-items: center;
    gap: 8px;
    margin: 0 12px 8px;
    padding: 8px 10px;
    border-radius: var(--radius-s);
    background: var(--mint-bg);
    color: var(--mint);
    font-size: 12.5px;
    font-weight: 600;
    text-align: left;
  }
  .foot {
    display: flex;
    gap: 6px;
    padding: 10px 12px 6px;
    border-top: 1px solid var(--border);
  }
  .foot .active {
    border-color: var(--accent);
    color: var(--accent);
  }
  .statusline {
    padding: 0 14px 10px;
    font-size: 11px;
  }
</style>
