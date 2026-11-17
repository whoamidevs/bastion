<script lang="ts">
  import type { desktop, security } from '../../wailsjs/go/models';
  import { app, toast, errText } from '../lib/state.svelte';
  import { api } from '../lib/events';
  import { categoryTitle, severityClass, severityTitle, statusGlyph, scoreColor, time } from '../lib/format';
  import ScoreRing from '../components/ScoreRing.svelte';
  import Waiting from '../components/Waiting.svelte';
  import { RefreshCw, FileText, Wrench } from 'lucide-svelte';

  let { server }: { server: desktop.ServerView } = $props();
  let result = $state<desktop.Assessment | null>(null);
  let busy = $state(false);
  let selected = $state<security.Finding | null>(null);
  let filter = $state<'all' | 'todo' | 'done' | 'info'>('todo');

  $effect(() => {
    void (async () => {
      const cached = await api.LastAssessment(server.ID);
      if (cached) {
        result = cached;
      } else if (server.state === 'online' && !busy) {
        await run();
      }
    })();
  });

  async function run() {
    busy = true;
    try {
      result = await api.Assess(server.ID);
      if (result.partial) toast('warn', 'Сбор данных прервался: часть проверок могла не выполниться');
    } catch (e) {
      toast('error', errText(e));
    } finally {
      busy = false;
    }
  }

  async function report() {
    try {
      const r = await api.SaveReport(server.ID);
      toast('ok', `Отчёт: ${r.markdown}`, 8000);
    } catch (e) {
      toast('error', errText(e));
    }
  }

  const counts = $derived.by(() => {
    const all = result?.findings ?? [];
    return {
      todo: all.filter((f) => f.status === 'fail' || f.status === 'warn').length,
      done: all.filter((f) => f.status === 'pass').length,
      info: all.filter((f) => f.status === 'info' || f.status === 'unknown').length,
    };
  });
  const list = $derived((result?.findings ?? []).filter((f) => {
    if (filter === 'all') return true;
    if (filter === 'todo') return f.status === 'fail' || f.status === 'warn';
    if (filter === 'done') return f.status === 'pass';
    return f.status === 'info' || f.status === 'unknown';
  }));

  const cats = $derived(Object.entries(result?.score.by_category ?? {}).sort((a, b) => a[1] - b[1]));

  function fix(f: security.Finding) {
    if (!f.check.fix) return;
    sessionStorage.setItem('bastion.playbook', f.check.fix);
    app.tab = 'playbooks';
  }
</script>

{#if !result}
  {#if server.state !== 'online'}
    <Waiting {server} text="Проверка безопасности выполняется на подключённом сервере." />
  {:else}
    <div class="empty"><div class="pulse muted">Собираю данные для 28 проверок…</div></div>
  {/if}
{:else}
  <div class="layout fade-in">
    <aside class="card side">
      <div class="ringrow">
        <ScoreRing score={result.score.total} size={150} sub={result.score.total >= 90 ? 'отлично' : result.score.total >= 70 ? 'хорошо' : result.score.total >= 40 ? 'требует внимания' : 'критично'} />
      </div>
      <div class="cats">
        {#each cats as [c, v]}
          <div class="cat">
            <span class="name">{categoryTitle[c] ?? c}</span>
            <div class="track"><div class="bar" style="width:{v}%;background:{scoreColor(v)}"></div></div>
            <span class="mono" style="color:{scoreColor(v)}">{v}</span>
          </div>
        {/each}
      </div>
      <p class="muted small">пройдено {result.score.passed} · провалено {result.score.failed} · предупреждений {result.score.warned}{#if result.score.unknown} · не проверено {result.score.unknown}{/if} · {time(result.at, true)}</p>
      {#if result.priority?.length}
        <h3 style="margin-top:14px">Сделать первым</h3>
        <ol class="prio">
          {#each result.priority as f}
            <li><button class="link" onclick={() => (selected = f)}>{f.check.title}</button></li>
          {/each}
        </ol>
      {/if}
      <div class="row" style="margin-top:14px">
        <button class="btn sm" onclick={run} disabled={busy}><RefreshCw size={13} class={busy ? 'spin' : ''} /> Проверить снова</button>
        <button class="btn sm ghost" onclick={report}><FileText size={13} /> Отчёт</button>
      </div>
    </aside>

    <section class="main">
      <div class="filters">
        {#each [['todo', `Нужно сделать · ${counts.todo}`], ['done', `Уже сделано · ${counts.done}`], ['info', `Справочно · ${counts.info}`], ['all', 'Все']] as [k, label]}
          <button class="chip" class:active={filter === k} onclick={() => (filter = k as typeof filter)}>{label}</button>
        {/each}
        <span class="muted small" style="margin-left:auto">{list.length} из {result.findings.length}</span>
      </div>
      <div class="findings">
        {#each list as f (f.check.id)}
          {@const g = statusGlyph(f.status)}
          <button class="finding" class:active={selected?.check.id === f.check.id} onclick={() => (selected = f)}>
            <span class="g {g.cls}">{g.glyph}</span>
            <span class="pill {severityClass(f.check.severity)}">{severityTitle[f.check.severity]}</span>
            <span class="t">{f.check.title}</span>
            <span class="e muted">{f.evidence}</span>
            {#if f.check.fix && (f.status === 'fail' || f.status === 'warn')}<span class="fixmark accent" title="можно исправить плейбуком"><Wrench size={13} /></span>{/if}
          </button>
        {/each}
      </div>
    </section>

    {#if selected}
      <aside class="card detail fade-in">
        <div class="row">
          <span class="pill {severityClass(selected.check.severity)}">{severityTitle[selected.check.severity]}</span>
          <span class="muted mono small">{selected.check.id}</span>
          <button class="btn ghost icon sm" style="margin-left:auto" onclick={() => (selected = null)}>✕</button>
        </div>
        <h2 style="margin-top:8px">{selected.check.title}</h2>
        <dl class="kv" style="margin-top:12px;grid-template-columns:100px 1fr">
          <dt>Статус</dt><dd class={statusGlyph(selected.status).cls}>{statusGlyph(selected.status).glyph} {selected.status}</dd>
          {#if selected.evidence}<dt>Что видим</dt><dd class="selectable">{selected.evidence}</dd>{/if}
          {#if selected.detail}<dt>Подробнее</dt><dd class="selectable">{selected.detail}</dd>{/if}
          <dt>Что сделать</dt><dd class="selectable">{selected.check.advice}</dd>
          <dt>Вес</dt><dd class="muted">−{selected.check.weight} баллов при провале</dd>
        </dl>
        {#if selected.check.fix}
          <button class="btn primary" style="margin-top:14px" onclick={() => fix(selected!)}><Wrench size={14} /> Исправить плейбуком «{selected.check.fix}»</button>
        {/if}
      </aside>
    {/if}
  </div>
{/if}

<style>
  .layout {
    display: grid;
    grid-template-columns: 300px 1fr;
    gap: 14px;
    align-items: start;
  }
  .layout:has(.detail) {
    grid-template-columns: 300px 1fr 340px;
  }
  .layout > * {
    min-width: 0;
  }
  @media (max-width: 1280px) {
    .layout:has(.detail) {
      grid-template-columns: 260px 1fr;
    }
    .layout:has(.detail) .detail {
      grid-column: 1 / -1;
    }
  }
  @media (max-width: 1000px) {
    .layout,
    .layout:has(.detail) {
      grid-template-columns: 1fr;
    }
    .side {
      position: static;
    }
  }
  .side {
    position: sticky;
    top: 0;
  }
  .ringrow {
    display: flex;
    justify-content: center;
    margin: 4px 0 14px;
  }
  .cats {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .cat {
    display: grid;
    grid-template-columns: 96px 1fr 30px;
    gap: 10px;
    align-items: center;
    font-size: 12.5px;
  }
  .cat .name {
    color: var(--text-2);
  }
  .track {
    height: 6px;
    border-radius: 999px;
    background: var(--bg-3);
    overflow: hidden;
  }
  .bar {
    height: 100%;
    border-radius: 999px;
    transition: width 0.8s var(--ease);
  }
  .small {
    font-size: 12px;
    margin-top: 10px;
  }
  .prio {
    margin: 6px 0 0;
    padding-left: 20px;
    font-size: 12.5px;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .link {
    text-align: left;
    color: var(--text);
    padding: 0;
  }
  .link:hover {
    color: var(--accent);
  }
  .filters {
    display: flex;
    gap: 6px;
    align-items: center;
    margin-bottom: 10px;
  }
  .chip {
    padding: 4px 10px;
    border-radius: 999px;
    border: 1px solid var(--border);
    color: var(--text-3);
    font-size: 12px;
  }
  .chip.active {
    background: var(--accent-bg);
    color: var(--accent);
    border-color: transparent;
  }
  .findings {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .finding {
    display: grid;
    grid-template-columns: 18px 52px minmax(200px, 1fr) minmax(0, 1.4fr) 18px;
    gap: 10px;
    align-items: center;
    padding: 8px 12px;
    border-radius: var(--radius-s);
    border: 1px solid transparent;
    background: var(--bg-1);
    text-align: left;
    transition: background 0.12s;
  }
  .finding:hover {
    background: var(--bg-hover);
  }
  .finding.active {
    border-color: var(--accent);
    background: var(--bg-2);
  }
  .g {
    font-size: 13px;
    text-align: center;
  }
  .t {
    font-weight: 500;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .e {
    font-size: 12px;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .fixmark {
    display: inline-flex;
  }
  .detail {
    position: sticky;
    top: 0;
  }
  :global(.spin) {
    animation: spin 1s linear infinite;
  }
  @keyframes spin {
    to {
      transform: rotate(360deg);
    }
  }
</style>
