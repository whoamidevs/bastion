<script lang="ts">
  import type { desktop } from '../../wailsjs/go/models';
  import { toast, errText } from '../lib/state.svelte';
  import { api } from '../lib/events';
  import Waiting from '../components/Waiting.svelte';
  import { RefreshCw } from 'lucide-svelte';

  let { server }: { server: desktop.ServerView } = $props();
  let unit = $state('');
  let search = $state('');
  let lines = $state(300);
  let text = $state('');
  let busy = $state(false);
  let box = $state<HTMLElement | null>(null);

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
    </div>
    <pre class="log selectable" bind:this={box}>{#each rows as r}<span class={r.cls}>{r.l}</span>
{/each}</pre>
  </div>
{/if}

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
