<script lang="ts">
  import type { desktop } from '../../wailsjs/go/models';
  import { app } from '../lib/state.svelte';
  import { stageTitle } from '../lib/format';

  let { server, compact = false }: { server: desktop.ServerView; compact?: boolean } = $props();
  const stages = $derived(app.stages[server.ID] ?? []);
  // Every step of this route, so the user sees what is ahead, not only what happened.
  const planned = $derived.by(() => {
    const list: string[] = [];
    if (server.uses_tor) list.push('tor');
    list.push('tcp', 'handshake', 'hostkey', 'auth', 'ready');
    return list;
  });
  const current = $derived(stages.length ? stages[stages.length - 1] : null);
  function status(st: string): 'done' | 'now' | 'todo' {
    const idx = planned.indexOf(st);
    const curIdx = current ? planned.indexOf(current.stage) : -1;
    if (current?.stage === 'ready') return 'done';
    if (idx < curIdx) return 'done';
    if (idx === curIdx) return st === 'ready' ? 'done' : 'now';
    return idx === curIdx + 1 ? 'now' : 'todo';
  }
</script>

<ol class="steps" class:compact>
  {#each planned as st}
    {@const s = status(st)}
    {@const ev = stages.find((x) => x.stage === st)}
    <li class={s}>
      <span class="mark">{s === 'done' ? '✔' : s === 'now' ? '●' : '○'}</span>
      <span>{stageTitle(st, server)}</span>
      {#if ev?.detail && st !== 'tcp' && st !== 'handshake'}<span class="mono detail">{st === 'auth' ? (ev.detail === 'key' ? 'ключом' : ev.detail === 'password' ? 'паролем' : ev.detail) : ev.detail}</span>{/if}
    </li>
  {/each}
</ol>

<style>
  .steps {
    list-style: none;
    margin: 6px 0 0;
    padding: 0;
    text-align: left;
    display: flex;
    flex-direction: column;
    gap: 6px;
    max-width: 560px;
    width: 100%;
  }
  .steps.compact {
    gap: 3px;
    font-size: 12.5px;
  }
  .steps li {
    display: grid;
    grid-template-columns: 18px 1fr;
    gap: 8px;
    align-items: baseline;
    color: var(--text-3);
  }
  .steps li.done {
    color: var(--text-2);
  }
  .steps li.done .mark {
    color: var(--mint);
  }
  .steps li.now {
    color: var(--text);
  }
  .steps li.now .mark {
    color: var(--accent);
    animation: pulse 1.2s ease-in-out infinite;
  }
  .detail {
    grid-column: 2;
    font-size: 11.5px;
    color: var(--text-4);
    overflow-wrap: anywhere;
  }
</style>
