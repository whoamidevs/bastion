<script lang="ts">
  import type { desktop } from '../../wailsjs/go/models';
  import { api } from '../lib/events';
  import { scoreColor, when } from '../lib/format';

  // `stamp` changes after every new check, so the history reloads.
  let { serverId, stamp = '' }: { serverId: string; stamp?: string } = $props();
  let points = $state<desktop.ScorePoint[]>([]);

  $effect(() => {
    void stamp;
    void api.ScoreHistory(serverId).then((p) => (points = p ?? [])).catch(() => (points = []));
  });

  const W = 260;
  const H = 70;
  const path = $derived.by(() => {
    if (points.length < 2) return '';
    const n = points.length;
    return points
      .map((p, i) => `${i === 0 ? 'M' : 'L'}${((i / (n - 1)) * (W - 8) + 4).toFixed(1)},${(H - 4 - (p.total / 100) * (H - 8)).toFixed(1)}`)
      .join(' ');
  });
  const dots = $derived(points.map((p, i) => ({ x: points.length < 2 ? W / 2 : (i / (points.length - 1)) * (W - 8) + 4, y: H - 4 - (p.total / 100) * (H - 8), p })));
  // Latest changes first; only assessments where something moved.
  const moves = $derived([...points].reverse().filter((p, i, arr) => i < arr.length - 1 && (p.delta !== 0 || p.changes?.length)).slice(0, 4));

  function statusWord(s: string): string {
    return { pass: 'в порядке', fail: 'не в порядке', warn: 'частично', info: 'справочно', unknown: 'не проверено', '': 'новая проверка' }[s] ?? s;
  }
</script>

<div class="hist">
  <h3>Как менялась оценка</h3>
  {#if points.length < 2}
    <p class="muted small">История появится после следующей проверки: Bastion Terminal запоминает каждую оценку и показывает, что её изменило.</p>
  {:else}
    <svg viewBox="0 0 {W} {H}" class="chart" role="img" aria-label="График оценки безопасности">
      <line x1="4" x2={W - 4} y1={H - 4 - 0.8 * (H - 8)} y2={H - 4 - 0.8 * (H - 8)} class="grid" />
      <line x1="4" x2={W - 4} y1={H - 4 - 0.5 * (H - 8)} y2={H - 4 - 0.5 * (H - 8)} class="grid" />
      <path d={path} class="line" />
      {#each dots as d}
        <circle cx={d.x} cy={d.y} r="3" fill={scoreColor(d.p.total)}><title>{when(d.p.at)}: {d.p.total}</title></circle>
      {/each}
    </svg>
    <div class="range muted small"><span>{when(points[0].at)}</span><span>{when(points[points.length - 1].at)}</span></div>
    {#each moves as m}
      <div class="move">
        <div class="mh">
          <span class="muted small">{when(m.at)}</span>
          <b class="mono" style="color:{scoreColor(m.total)}">{m.total}</b>
          {#if m.delta}<span class="mono small" class:ok={m.delta > 0} class:bad={m.delta < 0}>{m.delta > 0 ? '+' : ''}{m.delta}</span>{/if}
        </div>
        <ul>
          {#each (m.changes ?? []).slice(0, 4) as c}
            <li>
              <span class="mono" class:ok={c.points > 0} class:bad={c.points < 0}>{c.points > 0 ? '+' : ''}{c.points}</span>
              «{c.title}»: {statusWord(c.to)}{#if c.evidence && c.points < 0} <span class="muted">({c.evidence})</span>{/if}
            </li>
          {/each}
        </ul>
      </div>
    {/each}
  {/if}
</div>

<style>
  .hist {
    margin-top: 16px;
    border-top: 1px solid var(--border);
    padding-top: 12px;
  }
  .chart {
    width: 100%;
    height: auto;
    display: block;
    margin-top: 6px;
  }
  .grid {
    stroke: var(--border);
    stroke-dasharray: 2 3;
  }
  .line {
    fill: none;
    stroke: var(--accent);
    stroke-width: 1.6;
  }
  .range {
    display: flex;
    justify-content: space-between;
  }
  .small {
    font-size: 11.5px;
  }
  .move {
    margin-top: 10px;
    font-size: 12.5px;
  }
  .mh {
    display: flex;
    gap: 8px;
    align-items: baseline;
  }
  ul {
    margin: 4px 0 0;
    padding-left: 16px;
    display: flex;
    flex-direction: column;
    gap: 2px;
    color: var(--text-2);
  }
</style>
