<script lang="ts">
  import type { desktop } from '../../wailsjs/go/models';
  import { app, toast, errText } from '../lib/state.svelte';
  import { api } from '../lib/events';
  import { Plug } from 'lucide-svelte';
  let { server, text = 'Данные появятся после подключения.' }: { server: desktop.ServerView; text?: string } = $props();
  async function connect() {
    try {
      await api.Connect(server.ID);
    } catch (e) {
      toast('error', errText(e));
    }
  }
</script>

<div class="empty fade-in">
  {#if server.state === 'connecting'}
    <div class="spinner"></div>
    <p>Подключаюсь через <b>{server.route_string}</b>…</p>
    {#if app.infoLine}<p class="muted small">{app.infoLine}</p>{/if}
  {:else if server.state === 'online' && app.snapErrors[server.ID]}
    <p>Соединение есть, но собрать статистику не удалось.</p>
    <p class="bad small selectable" style="max-width:560px">{app.snapErrors[server.ID]}</p>
    <p class="muted small">Сбор требует POSIX-shell на сервере (sh, /proc). Терминал и журнал работают без него; следующая попытка через {Math.round((app.info?.settings?.PollInterval ?? 5e9) / 1e9)} с.</p>
  {:else if server.state === 'online'}
    <div class="spinner"></div>
    <p>Первый опрос сервера…</p>
  {:else}
    <p>{text}</p>
    {#if server.error}<p class="bad small selectable" style="max-width:560px">{server.error}</p>{/if}
    <button class="btn primary" onclick={connect}><Plug size={15} /> Подключить</button>
  {/if}
</div>

<style>
  .spinner {
    width: 26px;
    height: 26px;
    border-radius: 50%;
    border: 3px solid var(--bg-3);
    border-top-color: var(--accent);
    animation: spin 0.9s linear infinite;
  }
  @keyframes spin {
    to {
      transform: rotate(360deg);
    }
  }
  .small {
    font-size: 12.5px;
  }
</style>
