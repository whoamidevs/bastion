<script lang="ts">
  import { cf, query } from '../../lib/coolify';
  import { errText } from '../../lib/state.svelte';
  import { RefreshCw } from 'lucide-svelte';

  // sources: what can be read, e.g. the application itself or each part of a service.
  let { server, sources }: { server: string; sources: { label: string; path: string }[] } = $props();

  let at = $state(0);
  let lines = $state(200);
  let live = $state(false);
  let text = $state('');
  let err = $state('');
  let busy = $state(false);
  let box = $state<HTMLPreElement | null>(null);
  const path = $derived(sources[Math.min(at, sources.length - 1)]?.path ?? '');

  async function load(quiet = false) {
    if (!path) return;
    if (!quiet) busy = true;
    try {
      const r = await cf(server, 'GET', path + query({ lines }));
      text = (typeof r === 'string' ? r : (r?.logs ?? '')) || '(вывода нет)';
      err = '';
      queueMicrotask(() => box && (box.scrollTop = box.scrollHeight));
    } catch (e) {
      err = errText(e);
    } finally {
      busy = false;
    }
  }
  $effect(() => {
    void path;
    void lines;
    void load();
  });
  $effect(() => {
    if (!live) return;
    const t = setInterval(() => !document.hidden && !busy && void load(true), 5000);
    return () => clearInterval(t);
  });
</script>

<div class="cf-bar">
  {#if sources.length > 1}
    <select bind:value={at}>{#each sources as s, i}<option value={i}>{s.label}</option>{/each}</select>
  {/if}
  <select bind:value={lines}><option value={100}>100 строк</option><option value={200}>200 строк</option><option value={1000}>1000 строк</option><option value={5000}>5000 строк</option></select>
  <label class="chk"><input type="checkbox" bind:checked={live} /> обновлять каждые 5 секунд</label>
  <span class="grow"></span>
  <button class="btn sm ghost" onclick={() => load()} disabled={busy}><RefreshCw size={13} class={busy ? 'spin' : ''} /> обновить</button>
</div>
{#if sources.length === 0}
  <p class="muted">У этого ресурса нет частей с логами.</p>
{:else if err}
  <p class="bad small selectable" style="white-space:pre-wrap">{err}</p>
{:else}
  <div class="cf-box"><pre class="cf-pre selectable tall" bind:this={box}>{text || '…'}</pre></div>
{/if}

<style>
  .chk {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font-size: 12.5px;
    cursor: pointer;
  }
  select {
    font-size: 12.5px;
    padding: 4px 8px;
  }
  .tall {
    max-height: 560px;
  }
  .small {
    font-size: 12px;
  }
</style>
