<script lang="ts">
  // Progress of background work: finished steps, the current one, the end of a failure.
  import type { desktop } from '../../../../wailsjs/go/models';
  import { Check, X } from 'lucide-svelte';
  let { job, pct = 0 }: { job: desktop.CryptJob; pct?: number } = $props();
  const steps = $derived((job.lines ?? []).filter((l) => l.startsWith('== ')).map((l) => l.slice(3)));
  const notes = $derived((job.lines ?? []).filter((l) => !l.startsWith('== ')).map((l) => l.replace(/^(!!|--) /, '')));
  const running = $derived(job.state === 'running');
  const failed = $derived(job.state === 'fail' || job.state === 'broken');
</script>

<ul class="steps">
  {#each steps as s, i}
    {@const last = i === steps.length - 1}
    <li class:now={running && last} class:bad={failed && last}>
      <span class="mark">{#if running && last}<span class="spinner"></span>{:else if failed && last}<X size={13} />{:else}<Check size={13} />{/if}</span>
      {s}{#if running && last && pct > 0}<b class="mono"> {pct}%</b>{/if}
    </li>
  {/each}
  {#if running && !steps.length}<li class="now"><span class="mark"><span class="spinner"></span></span> Начинаю…</li>{/if}
</ul>
{#if running && pct > 0}<div class="bar"><span style="transform:translateX({pct - 100}%)"></span></div>{/if}
{#if notes.length && !running}<pre class="notes selectable" class:bad={failed}>{notes.slice(-8).join('\n')}</pre>{/if}

<style>
  .steps {
    list-style: none;
    margin: 10px 0 0;
    padding: 0;
    display: grid;
    gap: 6px;
    font-size: 13px;
    color: var(--text-2);
  }
  li {
    display: flex;
    gap: 8px;
    align-items: center;
  }
  li.now {
    color: var(--text);
  }
  .mark {
    display: inline-flex;
    width: 16px;
    flex: none;
    justify-content: center;
    color: var(--mint);
  }
  .bad .mark {
    color: var(--rose);
  }
  .spinner {
    width: 12px;
    height: 12px;
    border-radius: 50%;
    border: 2px solid var(--bg-3);
    border-top-color: var(--accent);
    animation: turn 0.9s linear infinite;
  }
  @keyframes turn {
    to {
      transform: rotate(360deg);
    }
  }
  .bar {
    height: 6px;
    border-radius: 3px;
    background: var(--bg-3);
    margin-top: 10px;
    overflow: hidden;
  }
  .bar span {
    display: block;
    height: 100%;
    background: var(--accent);
    transition: transform 0.6s var(--ease);
  }
  .notes {
    margin: 10px 0 0;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    font-family: inherit;
    font-size: 12.5px;
    color: var(--text-3);
  }
  .notes.bad {
    color: var(--rose);
  }
</style>
