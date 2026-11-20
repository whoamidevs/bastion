<script lang="ts">
  import type { desktop } from '../../wailsjs/go/models';
  import { app, toast, errText } from '../lib/state.svelte';
  import { api } from '../lib/events';
  import Waiting from '../components/Waiting.svelte';
  import IssueModal from '../components/IssueModal.svelte';
  import { RefreshCw, Download, MessageSquareText } from 'lucide-svelte';

  let { server }: { server: desktop.ServerView } = $props();
  let unit = $state('');
  let search = $state('');
  let lines = $state(300);
  let text = $state('');
  let busy = $state(false);
  let box = $state<HTMLElement | null>(null);
  let issue = $state(false);
  let saving = $state(false);

  // The unit can be handed over by another tab (Services → «Логи»).
  try {
    const u = sessionStorage.getItem('bastion.logs.unit');
    if (u) {
      unit = u;
      sessionStorage.removeItem('bastion.logs.unit');
    }
  } catch {
    /* no storage */
  }

  $effect(() => {
    if (app.ask === 'issue') {
      app.ask = '';
      issue = true;
    }
  });

  async function saveAll() {
    saving = true;
    try {
      const r = await api.SaveLog(server.ID, unit.trim(), '');
      if (r.path) toast('ok', `Лог сохранён: ${r.path} (${(r.bytes / 1024 / 1024).toFixed(1)} МБ)${r.cut ? ' — обрезан на 512 МБ' : ''}`, 9000);
    } catch (e) {
      toast('error', errText(e));
    } finally {
      saving = false;
    }
  }

  async function load() {
    if (server.state !== 'online') return;
    busy = true;
    try {
      text = await api.Logs(server.ID, unit.trim(), lines);
      requestAnimationFrame(() => box?.scrollTo({ top: box.scrollHeight }));
    } catch (e) {
      toast('error', errText(e));
    } finally {
      busy = false;
    }
  }
  $effect(() => {
    if (server.state === 'online' && !text) void load();
  });

  const rows = $derived.by(() => {
    const q = search.trim().toLowerCase();
    return text
      .split('\n')
      .filter((l) => l && (!q || l.toLowerCase().includes(q)))
      .map((l) => {
        const low = l.toLowerCase();
        const cls = low.includes('error') || low.includes('failed') || low.includes('invalid user') ? 'bad' : low.includes('warn') ? 'warn' : low.includes('accepted publickey') || low.includes('accepted password') ? 'ok' : '';
        return { l, cls };
      });
  });
</script>

{#if server.state !== 'online'}
  <Waiting {server} text="Логи читаются с подключённого сервера (journalctl, с fallback на syslog)." />
{:else}
  <div class="wrap fade-in">
    <div class="bar">
      <input class="mono" placeholder="какой сервис: ssh, nginx, docker… (пусто — все)" bind:value={unit} onkeydown={(e) => e.key === 'Enter' && load()} />
      <select bind:value={lines} onchange={load}><option value={100}>100</option><option value={300}>300</option><option value={1000}>1000</option></select>
      <input placeholder="искать в строках" bind:value={search} />
      <button class="btn sm" onclick={load} disabled={busy}><RefreshCw size={13} class={busy ? 'spin' : ''} /> Обновить</button>
      <span class="muted small">{rows.length} строк</span>
      <span class="grow"></span>
      <button class="btn sm ghost" onclick={saveAll} disabled={saving} title={unit.trim() ? `Весь журнал сервиса ${unit.trim()} в файл` : 'Весь журнал с последней загрузки сервера в файл'}><Download size={13} class={saving ? 'spin' : ''} /> Скачать целиком</button>
      <button class="btn sm ghost" onclick={() => (issue = true)} title="Собрать описание проблемы для вопроса на форуме или в поддержку"><MessageSquareText size={13} /> Для вопроса</button>
    </div>
    <pre class="log selectable" bind:this={box}>{#each rows as r}<span class={r.cls}>{r.l}</span>
{/each}</pre>
  </div>
{/if}
{#if issue}<IssueModal serverId={server.ID} unit={unit.trim()} onclose={() => (issue = false)} />{/if}

<style>
  .wrap {
    display: flex;
    flex-direction: column;
    height: 100%;
    gap: 10px;
  }
  .bar {
    display: flex;
    gap: 8px;
    align-items: center;
    flex-wrap: wrap;
  }
  .bar input:first-child {
    width: 320px;
    max-width: 100%;
    flex: 1 1 200px;
  }
  .log {
    flex: 1;
    margin: 0;
    padding: 12px 14px;
    background: var(--bg-1);
    border: 1px solid var(--border);
    border-radius: var(--radius);
    overflow: auto;
    font-size: 12px;
    line-height: 1.55;
    white-space: pre;
  }
  .small {
    font-size: 12px;
  }
</style>
