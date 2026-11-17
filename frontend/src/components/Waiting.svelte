<script lang="ts">
  import type { desktop } from '../../wailsjs/go/models';
  import { app, toast, errText } from '../lib/state.svelte';
  import { api } from '../lib/events';
  import { errLines } from '../lib/format';
  import Stages from './Stages.svelte';
  import { Plug, KeyRound } from 'lucide-svelte';
  let { server, text = 'Данные появятся после подключения.' }: { server: desktop.ServerView; text?: string } = $props();
  async function connect() {
    try {
      await api.Connect(server.ID);
    } catch (e) {
      toast('error', errText(e));
    }
  }
  const err = $derived(errLines(server.error));

  let forgetting = $state(false);
  // The server was reinstalled on purpose: drop the old key, then connect as on
  // first contact (the new fingerprint is shown for confirmation).
  async function forgetAndConnect() {
    forgetting = true;
    try {
      await api.ForgetHostKey(server.ID);
      await api.Connect(server.ID);
    } catch (e) {
      toast('error', errText(e));
    } finally {
      forgetting = false;
    }
  }
</script>

<div class="empty fade-in">
  {#if server.state === 'connecting'}
    <div class="spinner"></div>
    <p>Подключаюсь к <b>{server.Name}</b> {server.uses_tor ? 'через Tor' : server.route_kind === 'direct' ? 'напрямую' : 'через ' + server.route_string}…</p>
    <Stages {server} />
    {#if app.infoLine}<p class="muted small">{app.infoLine}</p>{/if}
  {:else if server.state === 'online' && app.snapErrors[server.ID]}
    <p>Соединение есть, но собрать статистику не удалось.</p>
    <p class="bad small selectable" style="max-width:560px">{app.snapErrors[server.ID]}</p>
    <p class="muted small">Для сбора данных на сервере нужен обычный Linux с командной оболочкой sh. Терминал и журнал работают и без этого; следующая попытка через {Math.round((app.info?.settings?.PollInterval ?? 5e9) / 1e9)} с.</p>
  {:else if server.state === 'online'}
    <div class="spinner"></div>
    <p>Подключено. Собираю первые данные о сервере…</p>
  {:else}
    <p>{text}</p>
    {#if err}
      <div class="errbox selectable">
        <p class="bad">{err.msg}</p>
        {#if err.raw}<p class="dim mono raw">{err.raw}</p>{/if}
      </div>
    {/if}
    {#if server.key_changed}
      <div class="row">
        <button class="btn" onclick={forgetAndConnect} disabled={forgetting}><KeyRound size={15} /> {forgetting ? 'Убираю старый ключ…' : 'Я переустанавливал сервер: забыть старый ключ и подключиться'}</button>
        <button class="btn ghost" onclick={connect}><Plug size={15} /> Подключить</button>
      </div>
      <p class="muted small" style="max-width:620px">После этого при подключении покажется отпечаток нового ключа. Сверьте его с тем, что показывает хостер, и только тогда подтверждайте.</p>
    {:else}
      <button class="btn primary" onclick={connect}><Plug size={15} /> Подключить</button>
    {/if}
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
    font-size: 12px;
  }
  .errbox {
    max-width: 620px;
    text-align: left;
    padding: 10px 14px;
    border: 1px solid var(--rose);
    border-radius: var(--radius);
    background: var(--rose-bg);
  }
  .raw {
    margin-top: 6px;
    font-size: 11.5px;
    overflow-wrap: anywhere;
  }
</style>
