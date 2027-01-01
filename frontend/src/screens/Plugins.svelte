<script lang="ts">
  import type { desktop } from '../../wailsjs/go/models';
  import { api } from '../lib/events';
  import { app, toast, errText } from '../lib/state.svelte';
  import Waiting from '../components/Waiting.svelte';
  import { Puzzle, RefreshCw, Download, Trash2, CheckCircle2 } from 'lucide-svelte';

  let { server }: { server: desktop.ServerView } = $props();
  type Plugin = { id: string; title: string; description: string; explain?: { what?: string; why?: string }; remove_id?: string; installed?: boolean | null; danger: boolean };
  let plugins = $state<Plugin[]>([]);
  let busy = $state(false);
  let loaded = $state(false);
  let tried = false;

  async function load() {
    busy = true;
    try {
      await api.RefreshEnv(server.ID).catch(() => {}); // what is installed may have just changed
      plugins = ((await api.Plugins(server.ID)) as any) ?? [];
      loaded = true;
    } catch (e) {
      toast('error', errText(e));
    } finally {
      busy = false;
    }
  }

  // Install/remove run through the playbook flow (plan, apply, journal), so the
  // user sees exactly what will happen before anything changes.
  function run(id: string) {
    sessionStorage.setItem('bastion.playbook', id);
    app.tab = 'playbooks';
  }

  $effect(() => {
    if (server.state !== 'online') {
      loaded = false;
      tried = false;
    } else if (!loaded && !busy && !tried) {
      tried = true; // after an error: no endless repeats
      void load();
    }
  });
</script>

{#if server.state !== 'online'}
  <Waiting {server} text="Плагины показываются, когда сервер подключён." />
{:else}
  <div class="head fade-in">
    <p class="muted">Плагины — это дополнительные программы для сервера. Установка и удаление идут как плейбуки: сначала план, потом применение с записью в журнал.</p>
    <button class="btn sm ghost" onclick={load} disabled={busy}><RefreshCw size={13} class={busy ? 'spin' : ''} /> обновить</button>
  </div>
  <div class="grid stagger">
    {#each plugins as p (p.id)}
      <div class="card plugin">
        <div class="row">
          <Puzzle size={18} class="ico" />
          <h2>{p.title}</h2>
          {#if p.installed === true}<span class="pill mint"><CheckCircle2 size={12} /> установлен</span>
          {:else if p.installed === false}<span class="pill dim">не установлен</span>
          {:else}<span class="pill dim">статус неизвестен</span>{/if}
        </div>
        <p class="muted desc">{p.explain?.what || p.description}</p>
        {#if p.explain?.why}<p class="desc why">{p.explain.why}</p>{/if}
        <div class="actions">
          {#if p.installed}
            <button class="btn sm" onclick={() => run(p.id)}><Download size={13} /> Переустановить / обновить настройки</button>
            {#if p.remove_id}<button class="btn sm danger" onclick={() => run(p.remove_id!)}><Trash2 size={13} /> Удалить</button>{/if}
          {:else}
            <button class="btn sm primary" onclick={() => run(p.id)}><Download size={13} /> Установить</button>
          {/if}
        </div>
      </div>
    {:else}
      {#if loaded}<div class="empty"><p class="muted">Плагинов пока нет. Свой плагин — это YAML-плейбук с category: plugin в папке playbooks настроек.</p></div>
      {:else}<div class="empty"><p class="muted">Проверяю, что установлено…</p></div>{/if}
    {/each}
  </div>
{/if}

<style>
  .head {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 12px;
    margin-bottom: 14px;
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(320px, 1fr));
    gap: 14px;
  }
  .plugin h2 {
    font-size: 15px;
    flex: 1;
  }
  .plugin :global(.ico) {
    color: var(--accent);
  }
  .desc {
    margin: 10px 0 12px;
    font-size: 12.5px;
  }
  .desc:has(+ .why) {
    margin-bottom: 6px;
  }
  .why {
    margin-top: 0;
    color: var(--text-2);
  }
  .actions {
    display: flex;
    gap: 8px;
    flex-wrap: wrap;
  }
  :global(.spin) {
    animation: spin 0.9s linear infinite;
  }
  @keyframes spin {
    to {
      transform: rotate(360deg);
    }
  }
</style>
