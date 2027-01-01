<script lang="ts">
  import type { desktop } from '../../wailsjs/go/models';
  import { EventsOn } from '../../wailsjs/runtime/runtime';
  import { toast, errText, app } from '../lib/state.svelte';
  import { api } from '../lib/events';
  import { statusGlyph, minutes } from '../lib/format';
  import Diff from '../components/Diff.svelte';
  import Explain from '../components/Explain.svelte';
  import Modal from '../components/Modal.svelte';
  import Waiting from '../components/Waiting.svelte';
  import { onDestroy } from 'svelte';
  import { Play, ShieldAlert, RotateCcw, CheckCircle2, FileCode2, Eye, EyeOff, Rocket } from 'lucide-svelte';

  let { server }: { server: desktop.ServerView } = $props();

  // Plain words for playbook preconditions (playbook.Requires).
  function requireTitle(r: string): string {
    return (
      {
        root: 'права администратора (root или sudo)',
        key_login: 'вход по ключу, а не по паролю',
        systemd: 'система со службами systemd (обычные Ubuntu и Debian)',
        firewall_known: 'понятный Bastion Terminal фаервол',
      } as Record<string, string>
    )[r] ?? r;
  }

  type Stage = 'list' | 'planning' | 'plan' | 'applying' | 'await' | 'confirming' | 'done';
  let items = $state<desktop.PlaybookView[]>([]);
  let current = $state<desktop.PlaybookView | null>(null);
  let vars = $state<Record<string, string>>({});
  let stage = $state<Stage>('list');
  let plan = $state<desktop.PlanView | null>(null);
  let run = $state<desktop.RunView | null>(null);
  let events = $state<{ kind: string; step: string; text: string; status: string }[]>([]);
  let error = $state('');
  let confirmApply = $state(false);
  let confirmRollback = $state(false);
  let source = $state('');
  let now = $state(Date.now());
  let pending = $state<any[]>([]);
  let reveal = $state<Record<string, boolean>>({});

  // Settings form: fields described by the playbook first, then any other vars
  // as plain inputs. Validation mirrors the server's (playbook.CheckVars).
  type Field = { var: string; label: string; hint?: string; placeholder?: string; options?: { value: string; label: string }[]; secret?: boolean; pattern?: string; error?: string; required?: boolean };
  const fields = $derived(((current as any)?.form ?? []) as Field[]);
  const extraVars = $derived(Object.keys(current?.vars ?? {}).filter((k) => !fields.some((f) => f.var === k)));
  function fieldError(f: Field): string {
    const v = (vars[f.var] ?? '').trim();
    if (!v) return f.required ? 'заполните поле' : '';
    if (f.options?.length && !f.options.some((o) => o.value === v)) return 'выберите один из вариантов';
    if (f.pattern) {
      try {
        if (!new RegExp('^(?:' + f.pattern + ')$').test(v)) return f.error || 'недопустимое значение';
      } catch {
        return '';
      }
    }
    return '';
  }
  const formInvalid = $derived(fields.some((f) => fieldError(f) !== ''));

  const catTitle: Record<string, string> = { ssh: 'SSH', firewall: 'Фаервол', bruteforce: 'Защита от подбора паролей', updates: 'Обновления', users: 'Пользователи', system: 'Система', plugin: 'Плагины' };
  const grouped = $derived.by(() => {
    const g = new Map<string, desktop.PlaybookView[]>();
    for (const p of items) {
      if (p.category === 'plugin-remove') continue; // reachable from the Plugins tab only
      if (!g.has(p.category)) g.set(p.category, []);
      g.get(p.category)!.push(p);
    }
    return [...g.entries()];
  });

  const tick = setInterval(() => (now = Date.now()), 1000);
  const off1 = EventsOn('playbook:event', (ev: any) => {
    if (ev.server_id !== server.ID) return;
    if (current && ev.playbook_id && ev.playbook_id !== current.id) return; // another playbook's run
    // A finished step replaces its own "started" line instead of repeating it.
    if (ev.kind === 'step_done') {
      const i = events.findLastIndex((x) => x.kind === 'step_start' && x.step === ev.step);
      if (i >= 0) {
        events[i] = ev;
        return;
      }
    }
    events.push(ev);
  });
  onDestroy(() => {
    clearInterval(tick);
    off1();
  });

  $effect(() => {
    void (async () => {
      items = (await api.Playbooks(server.ID)) ?? [];
      const want = sessionStorage.getItem('bastion.playbook');
      if (want) {
        sessionStorage.removeItem('bastion.playbook');
        const p = items.find((x) => x.id === want);
        if (p) {
          select(p);
          try {
            const pre = sessionStorage.getItem('bastion.playbook.vars');
            sessionStorage.removeItem('bastion.playbook.vars');
            if (pre) vars = { ...vars, ...JSON.parse(pre) };
          } catch {
            /* ignore */
          }
          // A playbook with a settings form opens on the form; others go straight to the plan.
          if (server.state === 'online' && !((p as any).form?.length)) await doPlan();
        }
      } else if (!current && items.length) {
        select(items[0]);
      }
      if (server.state === 'online') {
        try {
          pending = (await api.PendingRuns(server.ID)) ?? [];
        } catch {
          pending = [];
        }
      }
    })();
  });

  function select(p: desktop.PlaybookView) {
    current = p;
    vars = { ...(p.vars ?? {}) };
    reveal = {};
    stage = 'list';
    plan = null;
    run = null;
    error = '';
    source = '';
  }

  async function doPlan() {
    if (!current) return;
    stage = 'planning';
    error = '';
    try {
      plan = await api.Plan(server.ID, current.id, vars);
      stage = 'plan';
    } catch (e) {
      error = errText(e);
      stage = 'list';
    }
  }

  async function doApply() {
    if (!current) return;
    confirmApply = false;
    stage = 'applying';
    events = [];
    try {
      run = await api.Apply(server.ID, current.id, vars);
      if (run.error) {
        error = run.error;
        stage = 'done';
      } else if (run.confirmed) {
        stage = 'done';
        toast('ok', 'Плейбук применён');
      } else {
        stage = 'await';
      }
    } catch (e) {
      error = errText(e);
      stage = 'done';
    }
  }

  async function doConfirm() {
    if (!run) return;
    stage = 'confirming';
    try {
      const r = await api.ConfirmRun(run.id);
      if (r.error) {
        error = r.error;
        stage = 'await';
        toast('error', r.error, 10000);
      } else {
        run = r;
        stage = 'done';
        toast('ok', 'Подтверждено новой сессией, сторожевой таймер снят');
      }
    } catch (e) {
      error = errText(e);
      stage = 'await';
    }
  }

  async function doRollback() {
    if (!run) return;
    confirmRollback = false;
    stage = 'confirming';
    try {
      run = await api.RollbackRun(run.id);
      stage = 'done';
      toast('warn', 'Изменения откачены из бэкапа');
    } catch (e) {
      error = errText(e);
      stage = 'await';
    }
  }

  async function showSource() {
    if (!current) return;
    source = source ? '' : await api.PlaybookSource(current.id);
  }

  async function resolvePending(id: string, rollback: boolean) {
    try {
      await api.ResolvePending(server.ID, id, rollback);
      pending = (await api.PendingRuns(server.ID)) ?? [];
      toast('ok', rollback ? 'Откат выполнен' : 'Прогон подтверждён');
    } catch (e) {
      toast('error', errText(e));
    }
  }

  const deadlineLeft = $derived.by(() => {
    if (!run?.deadline) return 0;
    return Math.max(0, Math.round((new Date(run.deadline).getTime() - now) / 1000));
  });
  const watchdogTotal = $derived(Math.max(60, (app.info?.settings.WatchdogTimeout ?? 300e9) / 1e9));
</script>

<div class="layout fade-in">
  <aside class="list">
    <button class="baseline" onclick={() => (app.baseline = server.ID)} disabled={server.state !== 'online'} title="Ключ, пароли выключены, фаервол, fail2ban и автообновления — одной кнопкой">
      <Rocket size={15} />
      <span><b>Новый сервер за 5 минут</b><span class="muted">базовая защита одной кнопкой</span></span>
    </button>
    {#each grouped as [cat, list]}
      <div class="group">{catTitle[cat] ?? cat}</div>
      {#each list as p (p.id)}
        <button class="item" class:active={current?.id === p.id} class:na={!p.applicable} onclick={() => select(p)} disabled={stage !== 'list' && stage !== 'plan' && stage !== 'done'}>
          <span class="mark">{#if p.danger}<ShieldAlert size={14} class="bad" />{/if}</span>
          <span class="grow">{p.title}</span>
        </button>
      {/each}
    {/each}
    {#if pending.filter((p) => p.ID !== run?.id).length}
      <div class="group warn">Незавершённые применения</div>
      {#each pending.filter((p) => p.ID !== run?.id) as pr}
        <div class="pending">
          <div><b class="mono">{pr.ID}</b><div class="muted small">{pr.Playbook} · {pr.Status}</div></div>
          <div class="row">
            <button class="btn sm" onclick={() => resolvePending(pr.ID, true)}>Откатить</button>
            <button class="btn sm ghost" onclick={() => resolvePending(pr.ID, false)}>Подтвердить</button>
          </div>
        </div>
      {/each}
    {/if}
  </aside>

  <section class="main">
    {#if !current}
      <div class="empty">Выберите плейбук</div>
    {:else}
      <div class="head">
        <div class="grow">
          <h2>{current.title} <span class="muted small">v{current.version}</span></h2>
          {#if current.danger}<span class="pill rose" title="Если после изменений сервер станет недоступен, он сам вернёт старые настройки через несколько минут"><ShieldAlert size={12} /> влияет на доступ · с автооткатом</span>{/if}
          {#if !current.applicable}<span class="pill amber">не для {server.Env?.Distro}</span>{/if}
        </div>
        <button class="btn ghost sm" onclick={showSource}><FileCode2 size={13} /> YAML</button>
      </div>
      {@const ex = current.explain}
      {#if ex?.what}
        <div class="card explain-card">
          <Explain
            items={[
              { tone: 'what', label: 'Что это', text: ex.what },
              { tone: 'why', label: 'Зачем', text: ex.why },
              { tone: 'changes', label: 'Что поменяется для вас', text: ex.changes },
              { tone: 'risk', label: 'Что может пойти не так', text: ex.risk },
            ]}
          />
          <details class="tech">
            <summary>Технические подробности</summary>
            <p class="desc selectable">{current.description}</p>
          </details>
        </div>
      {:else}
        <p class="desc">{current.description}</p>
      {/if}

      {#if source}
        <pre class="src selectable">{source}</pre>
      {/if}

      {#if stage === 'list' || stage === 'planning'}
        <div class="grid-2" style="margin-top:14px">
          <div class="card">
            <h3>Настройки</h3>
            {#if fields.length === 0 && extraVars.length === 0}<p class="muted">нет</p>{/if}
            {#each fields as f (f.var)}
              {@const err = fieldError(f)}
              <div class="field">
                <span class="flabel">{f.label || f.var}</span>
                {#if f.options?.length}
                  <div class="seg" role="radiogroup" aria-label={f.label}>
                    {#each f.options as o}
                      <button type="button" role="radio" aria-checked={vars[f.var] === o.value} class:on={vars[f.var] === o.value} onclick={() => (vars[f.var] = o.value)}>{o.label}</button>
                    {/each}
                  </div>
                {:else if f.secret}
                  <div class="pw">
                    <input class="mono" class:invalid={err} type={reveal[f.var] ? 'text' : 'password'} autocomplete="off" spellcheck="false" bind:value={vars[f.var]} placeholder={f.placeholder ?? ''} aria-label={f.label} />
                    <button type="button" class="btn ghost sm" title={reveal[f.var] ? 'Скрыть' : 'Показать'} onclick={() => (reveal[f.var] = !reveal[f.var])}>
                      {#if reveal[f.var]}<EyeOff size={13} />{:else}<Eye size={13} />{/if}
                    </button>
                  </div>
                {:else}
                  <input class="mono" class:invalid={err} spellcheck="false" bind:value={vars[f.var]} placeholder={f.placeholder ?? ''} aria-label={f.label} />
                {/if}
                {#if err}<span class="ferr">{err}</span>{:else if f.hint}<span class="muted small">{f.hint}</span>{/if}
              </div>
            {/each}
            {#each extraVars as k}
              <label class="var"><span class="mono">{k}</span><input class="mono" bind:value={vars[k]} placeholder="пусто" /></label>
            {/each}
          </div>
          <div class="card">
            <h3>Шаги</h3>
            <ol class="steps">
              {#each current.steps as s}<li class:bad={s.danger}>{s.name}{#if s.stage}<span class="muted small"> · покажу, что изменится в файле</span>{/if}</li>{/each}
            </ol>
            {#if current.requires?.length}<p class="muted small" style="margin-top:8px">Нужно заранее: {current.requires.map(requireTitle).join('; ')}</p>{/if}
            {#if current.files?.length}<p class="muted small mono">{current.files.join(' · ')}</p>{/if}
          </div>
        </div>
        {#if error}<p class="bad" style="margin-top:12px">✖ {error}</p>{/if}
        <div class="actions">
          {#if server.state !== 'online'}
            <Waiting {server} text="Плейбуки применяются на подключённом сервере." />
          {:else}
            <button class="btn primary" onclick={doPlan} disabled={stage === 'planning' || formInvalid}><Play size={14} /> {stage === 'planning' ? 'Проверяю…' : 'Показать план'}</button>
            <span class="muted small">План строится на копиях файлов: на сервере ничего не изменится.</span>
          {/if}
        </div>
      {/if}

      {#if stage === 'plan' && plan}
        <div class="plan">
          {#if plan.blockers.length}
            <div class="block bad">
              <b>Применение заблокировано</b>
              <ul>{#each plan.blockers as b}<li>{b}</li>{/each}</ul>
            </div>
          {/if}
          {#each plan.warnings as w}<div class="block warn">▲ {w}</div>{/each}
          {#if current.danger}<p class="muted small">Страховка: если через {minutes(app.info?.settings.WatchdogTimeout ?? 300e9)} мин вы не подтвердите, что доступ сохранился, сервер сам вернёт старые настройки (механизм: <b>{plan.watchdog}</b>).</p>{/if}
          <div class="card">
            <h3>Шаги</h3>
            <ol class="plansteps">
              {#each plan.steps as s}
                {@const g = statusGlyph(s.status)}
                <li>
                  <div class="row"><span class={g.cls}>{g.glyph}</span><b>{s.name}</b><span class="muted small">{s.status === 'skipped' ? s.reason : s.status === 'simulated' ? 'симулировано, см. diff' : s.status === 'listed' ? 'будет выполнено' : s.error ?? ''}</span></div>
                  {#if s.command && s.status !== 'skipped'}<pre class="cmd selectable">{s.command.trim()}</pre>{/if}
                </li>
              {/each}
            </ol>
            {#if plan.no_changes}<p class="ok">✔ Изменений нет — сервер уже в нужном состоянии.</p>{/if}
          </div>
          {#each plan.diffs as d}
            <div class="card">
              <h3 class="mono" style="text-transform:none;letter-spacing:0">{d.Path} <span class="pill {d.Created ? 'mint' : 'amber'}">{d.Created ? 'будет создан' : 'изменён'}</span></h3>
              <Diff text={d.Diff} />
            </div>
          {/each}
          <div class="actions">
            <button class="btn" onclick={() => (stage = 'list')}>Назад</button>
            <button class="btn {current.danger ? 'danger' : 'primary'}" disabled={plan.blockers.length > 0 || plan.no_changes} onclick={() => (confirmApply = true)}>
              <Play size={14} /> Применить{current.danger ? ' со страховкой' : ''}
            </button>
          </div>
        </div>
      {/if}

      {#if stage === 'applying' || stage === 'await' || stage === 'confirming' || stage === 'done'}
        <div class="progress card">
          <h3>{stage === 'applying' ? 'Применяю…' : stage === 'await' ? 'Жду подтверждения' : stage === 'confirming' ? 'Открываю новую сессию…' : error ? 'Ошибка' : 'Готово'}</h3>
          {#each events as ev}
            <div class="ev">
              {#if ev.kind === 'step_start'}<span class="accent pulse">◍</span>
              {:else if ev.kind === 'step_done'}<span class={statusGlyph(ev.status).cls}>{statusGlyph(ev.status).glyph}</span>
              {:else if ev.kind === 'step_skip'}<span class="dim">↷</span>
              {:else if ev.kind === 'watchdog'}<span class="warn">⏱</span>
              {:else if ev.kind === 'rollback'}<span class="bad">↶</span>
              {:else if ev.kind === 'output'}<span class="accent">⎘</span>
              {:else}<span class="dim">·</span>{/if}
              {#if ev.kind === 'output'}<pre class="out selectable">{ev.text}</pre>{:else}<span>{ev.text}</span>{/if}
            </div>
          {/each}
          {#if run?.dir}<p class="muted small mono">run {run.id} · бэкап {run.dir}</p>{/if}
          {#if error}<p class="bad selectable">{error}</p>{/if}
        </div>

        {#if stage === 'await' && run}
          <div class="watchdog">
            <div class="row">
              <ShieldAlert size={18} class="bad" />
              <b>Сторожевой таймер: откат через {Math.floor(deadlineLeft / 60)}:{String(deadlineLeft % 60).padStart(2, '0')}</b>
              <span class="muted small">{run.watchdog}</span>
            </div>
            <div class="track"><div class="bar" style="transform:translateX({(-deadlineLeft / watchdogTotal) * 100}%)"></div></div>
            <p>Bastion Terminal откроет <b>новую</b> SSH-сессию тем же маршрутом. Если она работает, таймер снимается и изменения закрепляются. Если нет, сервер сам откатит конфиги по таймеру.</p>
            <div class="row">
              <button class="btn primary" onclick={doConfirm}><CheckCircle2 size={14} /> Доступ есть — закрепить изменения</button>
              <button class="btn" onclick={() => (confirmRollback = true)}><RotateCcw size={14} /> Вернуть как было</button>
            </div>
          </div>
        {/if}
        {#if stage === 'done'}
          <div class="actions"><button class="btn" onclick={() => select(current!)}>К списку</button></div>
        {/if}
      {/if}
    {/if}
  </section>
</div>

{#if confirmApply && current}
  <Modal title="Применить плейбук?" danger={current.danger} onclose={() => (confirmApply = false)}>
    <p>Плейбук «<b>{current.title}</b>» изменит настройки на <b>{server.Name}</b>.</p>
    {#if current.danger}
      <p style="margin-top:10px">Это изменение <b>может повлиять на вход по SSH</b>. Поэтому сначала на сервере включится страховка ({plan?.watchdog ?? 'таймер'}): если после изменений вы не подтвердите, что доступ сохранился, сервер сам вернёт старые настройки через {minutes(app.info?.settings.WatchdogTimeout ?? 300e9)} мин.</p>
    {/if}
    {#snippet footer()}
      <button class="btn" onclick={() => (confirmApply = false)}>Отмена</button>
      <button class="btn {current?.danger ? 'danger' : 'primary'}" onclick={doApply}>Применить</button>
    {/snippet}
  </Modal>
{/if}
{#if confirmRollback}
  <Modal title="Откатить изменения сейчас?" danger onclose={() => (confirmRollback = false)}>
    <p>Конфиги будут восстановлены из бэкапа, сервисы перезапущены.</p>
    {#snippet footer()}
      <button class="btn" onclick={() => (confirmRollback = false)}>Отмена</button>
      <button class="btn danger" onclick={doRollback}>Откатить</button>
    {/snippet}
  </Modal>
{/if}

<style>
  .layout {
    display: grid;
    grid-template-columns: 280px 1fr;
    gap: 16px;
    align-items: start;
  }
  .layout > * {
    min-width: 0;
  }
  @media (max-width: 1000px) {
    .layout {
      grid-template-columns: 1fr;
    }
    .layout > .list {
      position: static;
    }
  }
  .list {
    display: flex;
    flex-direction: column;
    gap: 2px;
    position: sticky;
    top: 0;
  }
  .group {
    font-size: 10.5px;
    text-transform: uppercase;
    letter-spacing: 0.1em;
    color: var(--text-4);
    padding: 12px 10px 6px;
    font-weight: 600;
  }
  .item {
    display: flex;
    gap: 8px;
    align-items: center;
    padding: 8px 10px;
    border-radius: var(--radius-s);
    text-align: left;
    font-weight: 500;
  }
  .item:hover {
    background: var(--bg-hover);
  }
  .item.active {
    background: var(--bg-3);
    box-shadow: inset 2px 0 0 var(--accent);
  }
  .item.na {
    opacity: 0.5;
  }
  .mark {
    width: 14px;
    display: inline-flex;
  }
  .pending {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 8px 10px;
    border: 1px solid var(--amber);
    border-radius: var(--radius-s);
    background: var(--amber-bg);
    margin: 4px 0;
  }
  .head {
    display: flex;
    align-items: flex-start;
    gap: 12px;
  }
  .head h2 {
    display: flex;
    align-items: baseline;
    gap: 8px;
    margin-bottom: 6px;
  }
  .explain-card {
    margin-top: 12px;
    max-width: 900px;
  }
  .tech {
    margin-top: 14px;
    border-top: 1px solid var(--border);
    padding-top: 10px;
  }
  .tech summary {
    cursor: pointer;
    font-size: 12.5px;
    color: var(--text-3);
  }
  .tech summary:hover {
    color: var(--text-2);
  }
  .desc {
    color: var(--text-2);
    margin-top: 8px;
    max-width: 80ch;
    white-space: pre-line;
  }
  .src {
    margin-top: 12px;
    padding: 12px;
    background: var(--bg);
    border: 1px solid var(--border);
    border-radius: var(--radius-s);
    max-height: 360px;
    overflow: auto;
    font-size: 12px;
  }
  .field {
    display: flex;
    flex-direction: column;
    gap: 5px;
    margin-bottom: 12px;
    font-size: 12.5px;
  }
  .flabel {
    font-weight: 500;
    color: var(--text-2);
  }
  .field input {
    width: 100%;
    min-width: 0;
  }
  .field input.invalid {
    border-color: var(--rose);
  }
  .ferr {
    color: var(--rose);
    font-size: 11.5px;
  }
  .pw {
    display: flex;
    gap: 6px;
    align-items: center;
  }
  .seg {
    display: inline-flex;
    flex-wrap: wrap;
    gap: 2px;
    padding: 2px;
    border-radius: var(--radius-s);
    background: var(--bg-2);
    border: 1px solid var(--border);
    align-self: flex-start;
    max-width: 100%;
  }
  .seg button {
    padding: 5px 12px;
    border-radius: calc(var(--radius-s) - 2px);
    color: var(--text-3);
    font-weight: 500;
  }
  .seg button:hover {
    color: var(--text);
  }
  .seg button.on {
    background: var(--bg-3);
    color: var(--text);
    box-shadow: inset 0 0 0 1px var(--accent);
  }
  .var {
    display: grid;
    grid-template-columns: 160px 1fr;
    gap: 10px;
    align-items: center;
    margin-bottom: 8px;
    font-size: 12.5px;
  }
  .steps,
  .plansteps {
    margin: 0;
    padding-left: 20px;
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .actions {
    display: flex;
    gap: 10px;
    align-items: center;
    flex-wrap: wrap;
    margin-top: 16px;
  }
  .small {
    font-size: 12px;
  }
  .plan {
    margin-top: 14px;
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
  .plan .card + .card {
    margin-top: 0;
  }
  .block {
    padding: 10px 14px;
    border-radius: var(--radius-s);
    border: 1px solid currentColor;
  }
  .block.bad {
    background: var(--rose-bg);
  }
  .block.warn {
    background: var(--amber-bg);
  }
  .block ul {
    margin: 6px 0 0;
    padding-left: 18px;
  }
  .out {
    margin: 2px 0 6px;
    padding: 8px 12px;
    background: var(--bg);
    border: 1px solid var(--accent-bg);
    border-radius: var(--radius-s);
    font-size: 12px;
    white-space: pre-wrap;
    color: var(--text);
  }
  .cmd {
    margin: 4px 0 0;
    padding: 6px 10px;
    background: var(--bg);
    border-radius: var(--radius-s);
    font-size: 11.5px;
    color: var(--sky);
    white-space: pre-wrap;
  }
  .progress {
    margin-top: 14px;
  }
  .ev {
    display: flex;
    gap: 10px;
    padding: 3px 0;
    font-size: 13px;
  }
  .watchdog {
    margin-top: 14px;
    padding: 16px 18px;
    border: 1px solid var(--rose);
    border-radius: var(--radius);
    background: var(--rose-bg);
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
  .watchdog .track {
    height: 6px;
    border-radius: 999px;
    background: var(--bg-3);
    overflow: hidden;
  }
  .watchdog .bar {
    height: 100%;
    background: var(--rose);
    transition: transform 1s linear;
  }
  .baseline {
    display: flex;
    gap: 10px;
    align-items: center;
    width: 100%;
    text-align: left;
    padding: 10px 12px;
    margin-bottom: 10px;
    border-radius: var(--radius-s);
    border: 1px solid var(--accent);
    background: var(--accent-bg);
    color: var(--accent);
  }
  .baseline span {
    display: flex;
    flex-direction: column;
    gap: 1px;
  }
  .baseline b {
    color: var(--text);
    font-size: 13px;
  }
  .baseline .muted {
    font-size: 11.5px;
  }
  .baseline:disabled {
    opacity: 0.55;
  }
</style>
