<script lang="ts">
  import type { desktop } from '../../../wailsjs/go/models';
  import { toast, errText, openFiles, openSecurity } from '../../lib/state.svelte';
  import { api } from '../../lib/events';
  import { createLoader } from '../../lib/load.svelte';
  import Waiting from '../../components/Waiting.svelte';
  import SecHead from '../../components/SecHead.svelte';
  import Explain from '../../components/Explain.svelte';
  import { ShieldCheck, ShieldAlert, AlertTriangle, Info, FolderOpen, Check, ChevronDown, ChevronRight, ScanSearch } from 'lucide-svelte';

  let { server }: { server: desktop.ServerView } = $props();
  const L = createLoader(() => api.Compromise(server.ID));
  const v = $derived(L.st.data);
  let open = $state<Record<string, boolean>>({});
  let accepting = $state('');

  function folder(p: string) {
    return p.slice(0, p.lastIndexOf('/')) || '/';
  }

  async function accept(keys: string[], label: string) {
    accepting = keys.join('|');
    try {
      await api.CompromiseAccept(server.ID, keys);
      if (L.st.data) {
        for (const s of L.st.data.sections) {
          s.findings = s.findings.filter((f) => !keys.includes(f.key));
        }
        recount();
      }
      toast('ok', label);
    } catch (e) {
      toast('error', errText(e));
    } finally {
      accepting = '';
    }
  }

  // Keep the section and overall verdicts in step after «Это моё».
  function recount() {
    const d = L.st.data;
    if (!d) return;
    const rank: Record<string, number> = { info: 1, warn: 2, danger: 3 };
    let top = 0;
    for (const s of d.sections) {
      const lvl = Math.max(0, ...s.findings.map((f) => rank[f.level] ?? 0));
      s.level = lvl >= 3 ? 'danger' : lvl === 2 ? 'warn' : 'ok';
      top = Math.max(top, lvl);
    }
    d.level = top >= 3 ? 'danger' : top === 2 ? 'warn' : 'clean';
    d.verdict = top >= 3 ? 'Есть серьёзные признаки взлома' : top === 2 ? 'Есть то, что стоит проверить' : 'Признаков взлома не найдено';
  }

  const counts = $derived.by(() => {
    const c = { danger: 0, warn: 0, info: 0 };
    for (const s of v?.sections ?? []) for (const f of s.findings) c[f.level as keyof typeof c]++;
    return c;
  });
  const countLine = $derived(
    [counts.danger && `опасного: ${counts.danger}`, counts.warn && `стоит проверить: ${counts.warn}`, counts.info && `для сведения: ${counts.info}`, `проверено разделов: ${v?.sections.length ?? 0}`]
      .filter(Boolean)
      .join(' · '),
  );
  const levelPill: Record<string, { cls: string; label: string }> = {
    danger: { cls: 'rose', label: 'опасно' },
    warn: { cls: 'amber', label: 'проверьте' },
    info: { cls: 'dim', label: 'для сведения' },
  };
</script>

{#if server.state !== 'online'}
  <Waiting {server} text="Проверка идёт на подключённом сервере." />
{:else}
  <div class="fade-in">
    <SecHead title="Признаки взлома" sub="Быстрый поиск следов, которые обычно оставляет взлом. Ничего на сервере не меняется: Bastion Terminal только читает." busy={L.st.busy} at={v?.at as any} onrefresh={v ? L.load : undefined} />
    {#if L.st.error}<p class="bad">{L.st.error}</p>{/if}

    {#if !v && !L.st.busy}
      <div class="card intro">
        <Explain
          items={[
            { tone: 'what', label: 'Что это', text: 'Проверка ищет самые частые следы взлома: руткиты и файлы известных вирусов, майнеры и спрятанные процессы, подозрительные соединения, незнакомые задачи и службы, лишние ключи и подмену входа, подменённые системные программы, веб-шеллы, опасные контейнеры и стёртые журналы.' },
            { tone: 'why', label: 'Зачем', text: 'Взломанный сервер редко выглядит взломанным: сайт работает, а на нём тихо майнят криптовалюту, рассылают спам или держат запасной вход. Эти следы видно, только если знать, куда смотреть.' },
            { tone: 'changes', label: 'Как это работает', text: 'Первая проверка запоминает, как сервер выглядит сейчас. Следующие показывают, что появилось нового. То, что вы знаете, отметьте кнопкой «Это моё», и Bastion Terminal перестанет об этом напоминать.' },
            { tone: 'risk', label: 'Важно', text: 'Это не антивирус. Чистый результат — хороший знак, но не гарантия. Проверка занимает несколько минут: Bastion Terminal просматривает весь диск.' },
          ]}
        />
        <div class="row" style="margin-top:14px">
          <button class="btn primary" onclick={L.load}><ScanSearch size={15} /> Проверить сервер</button>
        </div>
      </div>
    {:else if !v && L.st.busy}
      <div class="empty"><div class="pulse muted">Просматриваю диск, процессы, соединения, расписание и ключи… это может занять несколько минут</div></div>
    {/if}

    {#if v}
      <div class="card verdict lvl-{v.level}">
        <span class="vico">
          {#if v.level === 'clean'}<ShieldCheck size={22} />{:else}<ShieldAlert size={22} />{/if}
        </span>
        <div class="grow">
          <b>{v.verdict}</b>
          <div class="muted small">{countLine}</div>
          {#if v.first}<div class="note small"><Info size={12} /> Это первая проверка: Bastion Terminal запомнил, как сервер выглядит сейчас. В следующий раз он покажет только то, что появилось нового.</div>{/if}
          {#if v.extended}<div class="note small"><Info size={12} /> Bastion Terminal научился искать больше следов. То, что новые проверки нашли сейчас, он запомнил; дальше покажет только новое.</div>{/if}
          {#if !v.root}<div class="note small warn"><AlertTriangle size={12} /> Bastion Terminal вошёл без прав администратора: часть файлов не видна, проверка неполная.</div>{/if}
        </div>
      </div>

      {#each v.sections as s (s.id)}
        {@const expanded = open[s.id] ?? s.findings.some((f) => f.level !== 'info')}
        <div class="card section">
          <button class="shead" onclick={() => (open[s.id] = !expanded)}>
            <span class="dot lvl-{s.level}"></span>
            <span class="grow">
              <b>{s.title}</b>
              <span class="muted small">{[s.findings.length ? `найдено: ${s.findings.length}` : 'всё в порядке', s.summary].filter(Boolean).join(' · ')}</span>
            </span>
            {#if expanded}<ChevronDown size={16} />{:else}<ChevronRight size={16} />{/if}
          </button>
          {#if expanded}
            <div class="sbody">
              <Explain compact items={[
                { tone: 'what', label: 'Что проверяется', text: s.what },
                { tone: 'why', label: 'Почему это важно', text: s.why },
                { tone: 'how', label: 'Если что-то нашлось', text: s.do },
              ]} />
              {#if s.note}<p class="muted small note"><Info size={12} /> {s.note}</p>{/if}
              {#if s.findings.length}
                <div class="findings">
                  {#each s.findings as f (f.key)}
                    {@const p = levelPill[f.level] ?? levelPill.info}
                    <div class="finding lvl-{f.level}">
                      <div class="ftop">
                        <span class="pill {p.cls}">{p.label}</span>
                        {#if f.new}<span class="pill violet">новое</span>{/if}
                        <span class="ftitle mono selectable" title={f.title}>{f.title}</span>
                      </div>
                      {#if f.detail}<p class="fdetail selectable">{f.detail}</p>{/if}
                      {#if f.advice}<p class="fadvice"><b>Что делать:</b> {f.advice}</p>{/if}
                      <div class="facts">
                        {#if f.path}<button class="btn sm ghost" onclick={() => openFiles(folder(f.path ?? ''))}><FolderOpen size={13} /> Открыть папку</button>{/if}
                        {#if s.id === 'keys' || s.id === 'access'}<button class="btn sm ghost" onclick={() => openSecurity('users')}>Пользователи и ключи</button>{/if}
                        {#if s.id === 'network'}<button class="btn sm ghost" onclick={() => openSecurity('ports')}>Порты наружу</button>{/if}
                        {#if s.id === 'logs'}<button class="btn sm ghost" onclick={() => openSecurity('logins')}>Кто заходил</button>{/if}
                        {#if f.level !== 'info'}
                          <button class="btn sm" disabled={accepting === f.key} onclick={() => accept([f.key], 'Запомнил как нормальное — больше не покажу')} title="Вы знаете, что это: Bastion Terminal перестанет об этом напоминать"><Check size={13} /> Это моё</button>
                        {/if}
                      </div>
                    </div>
                  {/each}
                </div>
                {#if s.findings.filter((f) => f.level !== 'info').length > 1}
                  <div class="row" style="justify-content:flex-end;margin-top:8px">
                    <button class="btn sm ghost" onclick={() => accept(s.findings.filter((f) => f.level !== 'info').map((f) => f.key), 'Всё в разделе отмечено как ваше')}>Всё в разделе — моё</button>
                  </div>
                {/if}
              {/if}
            </div>
          {/if}
        </div>
      {/each}
      <p class="muted small foot">Это не антивирус: проверка ищет самые частые следы. Если нашлось что-то опасное, не спешите удалять — сначала сохраните находки (они подскажут, как вас взломали), смените пароли и ключи с другого компьютера и посмотрите «Кто заходил».</p>
    {/if}
  </div>
{/if}

<style>
  .small {
    font-size: 12px;
  }
  .intro {
    max-width: 860px;
  }
  .verdict {
    display: flex;
    gap: 14px;
    align-items: flex-start;
    margin-bottom: 12px;
  }
  .vico {
    flex: none;
    display: inline-flex;
    width: 42px;
    height: 42px;
    border-radius: 12px;
    align-items: center;
    justify-content: center;
    background: var(--mint-bg);
    color: var(--mint);
  }
  .verdict.lvl-warn .vico {
    background: var(--amber-bg);
    color: var(--amber);
  }
  .verdict.lvl-danger {
    border-color: var(--rose);
  }
  .verdict.lvl-danger .vico {
    background: var(--rose-bg);
    color: var(--rose);
  }
  .verdict b {
    font-size: 15px;
  }
  .note {
    display: flex;
    gap: 6px;
    align-items: center;
    margin-top: 6px;
    color: var(--text-3);
  }
  .note.warn {
    color: var(--amber);
  }
  .section {
    margin-bottom: 10px;
    padding: 0;
    overflow: hidden;
  }
  .shead {
    display: flex;
    width: 100%;
    gap: 10px;
    align-items: center;
    padding: 12px 14px;
    text-align: left;
    color: var(--text);
  }
  .shead:hover {
    background: var(--bg-hover);
  }
  .shead .grow {
    display: flex;
    flex-direction: column;
    gap: 2px;
    min-width: 0;
  }
  .dot {
    flex: none;
    width: 10px;
    height: 10px;
    border-radius: 50%;
    background: var(--mint);
  }
  .dot.lvl-warn {
    background: var(--amber);
  }
  .dot.lvl-danger {
    background: var(--rose);
  }
  .sbody {
    padding: 4px 14px 14px;
    border-top: 1px solid var(--border);
    padding-top: 12px;
  }
  .findings {
    display: grid;
    gap: 8px;
    margin-top: 12px;
  }
  .finding {
    border: 1px solid var(--border);
    border-radius: var(--radius-s);
    padding: 10px 12px;
    background: var(--bg);
    min-width: 0;
  }
  .finding.lvl-danger {
    border-color: var(--rose);
    background: var(--rose-bg);
  }
  .finding.lvl-warn {
    border-color: color-mix(in srgb, var(--amber) 55%, transparent);
  }
  .ftop {
    display: flex;
    gap: 6px;
    align-items: center;
    min-width: 0;
  }
  .ftitle {
    font-size: 12.5px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
  }
  .fdetail,
  .fadvice {
    margin: 6px 0 0;
    font-size: 12.5px;
    line-height: 1.5;
    max-width: 90ch;
    word-break: break-word;
  }
  .fadvice {
    color: var(--text-2, var(--text));
  }
  .facts {
    display: flex;
    gap: 6px;
    margin-top: 8px;
    flex-wrap: wrap;
  }
  .facts:empty {
    display: none;
  }
  .foot {
    margin-top: 10px;
    max-width: 860px;
  }
</style>
