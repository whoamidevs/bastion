<script lang="ts">
  import type { Snippet } from 'svelte';
  import { RefreshCw } from 'lucide-svelte';
  import { time } from '../lib/format';
  let {
    title,
    sub = '',
    busy = false,
    at = '',
    onrefresh,
    children,
  }: { title: string; sub?: string; busy?: boolean; at?: string; onrefresh?: () => void; children?: Snippet } = $props();
</script>

<div class="head">
  <div class="grow">
    <h2>{title}</h2>
    {#if sub}<p class="muted sub">{sub}</p>{/if}
  </div>
  <div class="acts">
    {#if children}{@render children()}{/if}
    {#if onrefresh}
      <button class="btn sm" onclick={onrefresh} disabled={busy} title={at ? `обновлено ${time(at)}` : ''}><RefreshCw size={13} class={busy ? 'spin' : ''} /> Обновить</button>
    {/if}
  </div>
</div>

<style>
  .head {
    display: flex;
    gap: 14px;
    align-items: flex-start;
    margin-bottom: 12px;
  }
  .grow {
    min-width: 0;
    flex: 1;
  }
  h2 {
    font-size: 16px;
  }
  .sub {
    font-size: 12.5px;
    margin-top: 3px;
    max-width: 760px;
  }
  .acts {
    display: flex;
    gap: 6px;
    flex: none;
    align-items: center;
  }
</style>
