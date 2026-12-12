<script lang="ts">
  import type { desktop } from '../../wailsjs/go/models';
  import { api } from '../lib/events';
  import { app, toast, errText } from '../lib/state.svelte';
  import Waiting from '../components/Waiting.svelte';
  import { newTab } from '../lib/terminals.svelte';
  import { RefreshCw, Play, Square, RotateCw, Pause, Trash2, ScrollText, Container, Box, Eraser, SlidersHorizontal, SquareTerminal } from 'lucide-svelte';

  let { server }: { server: desktop.ServerView } = $props();

  let view = $state<desktop.DockerView | null>(null);
  let busy = $state(false);
  let acting = $state(''); // "<action>:<target>" while a command runs
  let confirm = $state<{ action: string; target: string; text: string } | null>(null);
  let logsFor = $state('');
  let logs = $state('');
  let logsBusy = $state(false);
  let loadedFor = $state('');

  async function load(quiet = false) {
    if (!quiet) busy = true;
    try {
      view = await api.Docker(server.ID);
      loadedFor = server.ID;
    } catch (e) {
      if (!quiet) toast('error', errText(e));
    } finally {
      busy = false;
    }
  }

  async function run(action: string, target = '') {
    confirm = null;
    acting = `${action}:${target}`;
    try {
      const out = await api.DockerAction(server.ID, action, target);
      if (action === 'prune-containers' || action === 'prune-images') toast('ok', out ? out.split('\n').pop() ?? 'Готово' : 'Удалять было нечего');
      if (logsFor === target && (action === 'remove')) (logsFor = ''), (logs = '');
      if (limFor === target && action === 'remove') limFor = '';
      await load(true);
    } catch (e) {
      toast('error', errText(e), 8000);
    } finally {
      acting = '';
    }
  }

  function ask(action: string, target: string, text: string) {
    confirm = { action, target, text };
  }

  async function showLogs(name: string) {
    if (logsFor === name) {
      logsFor = '';
      logs = '';
      return;
    }
    logsFor = name;
    logsBusy = true;
    try {
      logs = (await api.DockerLogs(server.ID, name, 300)) || '(вывода нет)';
    } catch (e) {
      logs = errText(e);
    } finally {
      logsBusy = false;
    }
  }

  // Limits editor: one container at a time, opened under its row.
  type Swap = 'none' | 'same' | 'free' | 'keep';
  let limFor = $state('');
  let lim = $state<desktop.DockerLimitsView | null>(null);
  let limBusy = $state(false);
  let limSaving = $state(false);
  let limErr = $state('');
  let coolifyOn = $state(true); // also store the limits in Coolify
  let form = $state({ memOn: false, mem: 1, unit: 'gb' as 'mb' | 'gb', swap: 'none' as Swap, cpuOn: false, cpus: 1, pidsOn: false, pids: 512 });

  function fillForm(v: desktop.DockerLimitsView) {
    const l = v.limits;
    const gb = l.memory_mb >= 1024 && l.memory_mb % 128 === 0;
    form = {
      memOn: l.memory_mb > 0,
      mem: l.memory_mb > 0 ? (gb ? l.memory_mb / 1024 : l.memory_mb) : 1,
      unit: l.memory_mb > 0 && !gb ? 'mb' : 'gb',
      swap: l.memory_mb === 0 || l.swap_mb === 0 ? 'none' : l.swap_mb < 0 ? 'free' : l.swap_mb === l.memory_mb ? 'same' : 'keep',
      cpuOn: l.cpus > 0,
      cpus: l.cpus > 0 ? l.cpus : 1,
      pidsOn: l.pids > 0,
      pids: l.pids > 0 ? l.pids : 512,
    };
  }

  const memMB = $derived(form.memOn ? Math.round((Number(form.mem) || 0) * (form.unit === 'gb' ? 1024 : 1)) : 0);
  const want = $derived({
    memory_mb: memMB,
    swap_mb: !form.memOn || form.swap === 'free' ? -1 : form.swap === 'none' ? 0 : form.swap === 'same' ? memMB : (lim?.limits.swap_mb ?? 0),
    cpus: form.cpuOn ? Number(form.cpus) || 0 : 0,
    pids: form.pidsOn ? Math.round(Number(form.pids) || 0) : 0,
  });
  const limChanged = $derived(
    !!lim && (want.memory_mb !== lim.limits.memory_mb || want.swap_mb !== lim.limits.swap_mb || Math.abs(want.cpus - lim.limits.cpus) > 0.005 || want.pids !== lim.limits.pids),
  );
  // Coolify can keep these limits and does not hold them yet.
  const coolifySave = $derived(!!lim?.coolify?.can && coolifyOn);
  const limCanSave = $derived(limChanged || (coolifySave && !lim?.coolify?.same));
  const limProblem = $derived.by(() => {
    if (!lim) return '';
    if (form.memOn && memMB < 6) return 'Память: укажите не меньше 6 МБ.';
    if (form.cpuOn && want.cpus < 0.01) return 'Процессор: укажите число больше нуля, например 0.5 или 2.';
    if (form.cpuOn && lim.host_cpus > 0 && want.cpus > lim.host_cpus) return `Процессор: на сервере только ${lim.host_cpus} ${cores(lim.host_cpus)}.`;
    if (form.pidsOn && want.pids < 1) return 'Процессы: укажите число больше нуля.';
    return '';
  });

  async function openLimits(name: string) {
    if (limFor === name) {
      limFor = '';
      return;
    }
    limFor = name;
    lim = null;
    limErr = '';
    coolifyOn = true;
    limBusy = true;
    try {
      const v = await api.DockerLimits(server.ID, name);
      if (limFor !== name) return;
      lim = v;
      fillForm(v);
    } catch (e) {
      if (limFor === name) limErr = errText(e);
    } finally {
      if (limFor === name) limBusy = false;
    }
  }

  async function saveLimits(name: string) {
    limSaving = true;
    try {
      const changed = limChanged;
      const v = await api.DockerSetLimits(server.ID, name, want as desktop.DockerLimits, coolifySave);
      const kept = coolifySave && v.coolify?.same ? ' Coolify их запомнил: после деплоя они останутся.' : '';
      toast('ok', changed ? `Лимиты «${name}» изменены. Они уже действуют, контейнер не перезапускался.${kept}` : `Лимиты «${name}» записаны в Coolify: после деплоя они останутся.`, 7000);
      if (limFor === name) limFor = '';
      await load(true);
    } catch (e) {
      toast('error', errText(e), 10000);
      if (limFor === name) limFor = '';
      void load(true);
    } finally {
      limSaving = false;
    }
  }

  // Coolify's own field value in plain words: "0" is its "not limited".
  function coolifyText(v?: string) {
    const t = (v ?? '').trim();
    return t === '' || t === '0' ? 'без лимита' : t;
  }
  function cores(n: number) {
    const a = n % 10;
    const b = n % 100;
    return a === 1 && b !== 11 ? 'ядро' : a >= 2 && a <= 4 && (b < 12 || b > 14) ? 'ядра' : 'ядер';
  }
  function fmtMB(mb: number) {
    return mb >= 1024 ? `${parseFloat((mb / 1024).toFixed(2))} ГБ` : `${mb} МБ`;
  }
  // "220MiB" from docker stats -> megabytes.
  function usedMB(mem?: string) {
    const m = (mem ?? '').split('/')[0].trim().match(/^([\d.]+)\s*([A-Za-z]+)$/);
    if (!m) return 0;
    const k: Record<string, number> = { B: 1 / 1048576, KiB: 1 / 1024, kB: 1 / 1024, MiB: 1, MB: 1, GiB: 1024, GB: 1024 };
    return parseFloat(m[1]) * (k[m[2]] ?? 0);
  }

  function stateClass(s: string) {
    return s === 'running' ? 'mint' : s === 'paused' ? 'amber' : s === 'restarting' ? 'sky' : 'dim';
  }
  function stateLabel(s: string) {
    return s === 'running' ? 'работает' : s === 'paused' ? 'на паузе' : s === 'exited' ? 'остановлен' : s === 'created' ? 'создан' : s === 'restarting' ? 'перезапуск' : s;
  }

  // "25.59MiB / 7.751GiB" -> used "25.6 MiB", limit "7.75 GiB".
  function size(v: string) {
    const m = v.trim().match(/^([\d.]+)\s*([A-Za-z]+)$/);
    if (!m) return v.trim();
    const n = parseFloat(m[1]);
    const digits = n >= 100 ? 0 : n >= 10 ? 1 : 2;
    return `${parseFloat(n.toFixed(digits))} ${m[2]}`;
  }
  function memParts(mem: string) {
    const [used, limit] = mem.split('/');
    return { used: size(used ?? ''), limit: limit ? size(limit) : '' };
  }
  function pct(v?: string) {
    const n = parseFloat(v ?? '');
    return Number.isFinite(n) ? Math.min(100, Math.max(0, n)) : 0;
  }
  function loadClass(p: number) {
    return p >= 90 ? 'hot' : p >= 70 ? 'warm' : '';
  }

  $effect(() => {
    if (server.state === 'online' && loadedFor !== server.ID) void load();
    if (server.state !== 'online') {
      loadedFor = '';
      view = null;
    }
  });
  // Live usage: a light refresh while the tab is open and nothing else runs.
  $effect(() => {
    if (server.state !== 'online') return;
    const t = setInterval(() => {
      if (!busy && !acting && !confirm) void load(true);
    }, 15000);
    return () => clearInterval(t);
  });

  // Opens a terminal tab that drops straight into the container: bash where
  // the image has it, plain sh otherwise. Docker needs root, like the rest of
  // this screen.
  function shellIn(name: string) {
    if (!/^[A-Za-z0-9][A-Za-z0-9_.-]*$/.test(name)) {
      toast('error', 'У контейнера необычное имя: откройте терминал и подключитесь к нему вручную.');
      return;
    }
    const cmd = `docker exec -it ${name} sh -c 'command -v bash >/dev/null 2>&1 && exec bash || exec sh'`;
    newTab(server.ID, { title: name, command: (server.User === 'root' ? '' : 'sudo ') + cmd });
    app.tab = 'terminal';
  }
</script>

{#if server.state !== 'online'}
  <Waiting {server} text="Контейнеры показываются, когда сервер подключён." />
{:else if !view}
  <div class="empty fade-in"><div class="spinner"></div><p>Спрашиваю Docker…</p></div>
{:else if !view.available}
  <div class="empty fade-in">
    {#if view.error}
      <p>Docker установлен, но не отвечает.</p>
      <p class="bad small selectable mono" style="max-width:620px">{view.error}</p>
      <p class="muted small">Обычно это значит, что служба docker не запущена или у пользователя нет прав на неё. Переустановка во вкладке «Плагины» включает службу и выдаёт права.</p>
    {:else}
      <p>Docker на этом сервере не установлен.</p>
      <p class="muted small">Поставить его можно во вкладке «Плагины»: установка идёт как плейбук с планом и записью в журнал.</p>
    {/if}
    <div class="row">
      <button class="btn" onclick={() => (app.tab = 'plugins')}>Открыть «Плагины»</button>
      <button class="btn ghost" onclick={() => load()} disabled={busy}><RefreshCw size={13} class={busy ? 'spin' : ''} /> проверить снова</button>
    </div>
  </div>
{:else}
  <div class="head fade-in">
    <p class="muted">Docker {view.version} · контейнеров {view.containers.length}, работает {view.running} · образов {view.images.length}</p>
    <button class="btn sm ghost" onclick={() => load()} disabled={busy}><RefreshCw size={13} class={busy ? 'spin' : ''} /> обновить</button>
  </div>

  <div class="card fade-in">
    <div class="cardhead">
      <h3><Container size={15} /> Контейнеры</h3>
      {#if view.containers.some((c) => c.state !== 'running')}
        <button class="btn sm ghost" onclick={() => ask('prune-containers', '', 'Удалить все остановленные контейнеры? Их данные внутри контейнера пропадут; тома и образы останутся.')} disabled={!!acting}><Eraser size={13} /> убрать остановленные</button>
      {/if}
    </div>
    {#if view.containers.length === 0}
      <p class="muted">Контейнеров пока нет. Запустить первый можно в «Терминале», например: <span class="mono">docker run -d --name web -p 80:80 nginx</span></p>
    {:else}
      <div class="table-wrap">
      <table class="table compact wide">
        <thead><tr><th>Имя</th><th>Состояние</th><th>Образ</th><th>Порты</th><th class="num">CPU</th><th>Память</th><th></th></tr></thead>
        <tbody>
          {#each view.containers as c (c.id)}
            <tr class:dimrow={c.state !== 'running'}>
              <td class="name"><b>{c.name}</b><div class="muted small">{c.status}</div></td>
              <td class="nowrap"><span class="pill {stateClass(c.state)}">{stateLabel(c.state)}</span></td>
              <td class="mono muted image">{c.image}</td>
              <td class="mono small ports">{c.ports || '—'}</td>
              <td class="mono num nowrap">{c.cpu || '—'}</td>
              <td class="mem nowrap">
                {#if c.mem}
                  {@const m = memParts(c.mem)}
                  {@const p = pct(c.mem_pct)}
                  <div class="memline"><b class="mono">{m.used}</b>{#if m.limit}<span class="muted small">из {m.limit}</span>{/if}</div>
                  <div class="bar" title={c.mem_pct ? `${c.mem_pct} от лимита` : ''}><i class={loadClass(p)} style="width:{Math.max(p, 2)}%"></i></div>
                {:else}
                  <span class="muted">—</span>
                {/if}
              </td>
              <td class="actions"><div class="acts">
                {#if c.state === 'running'}
                  <button class="btn sm ghost icon" title="Остановить" onclick={() => run('stop', c.name)} disabled={!!acting}><Square size={13} /></button>
                  <button class="btn sm ghost icon" title="Перезапустить" onclick={() => run('restart', c.name)} disabled={!!acting}><RotateCw size={13} class={acting === `restart:${c.name}` ? 'spin' : ''} /></button>
                  <button class="btn sm ghost icon" title="Пауза" onclick={() => run('pause', c.name)} disabled={!!acting}><Pause size={13} /></button>
                {:else if c.state === 'paused'}
                  <button class="btn sm ghost icon" title="Снять с паузы" onclick={() => run('unpause', c.name)} disabled={!!acting}><Play size={13} /></button>
                {:else}
                  <button class="btn sm ghost icon" title="Запустить" onclick={() => run('start', c.name)} disabled={!!acting}><Play size={13} /></button>
                {/if}
                {#if c.state === 'running'}<button class="btn sm ghost icon" title="Терминал внутри контейнера" onclick={() => shellIn(c.name)}><SquareTerminal size={13} /></button>{/if}
                <button class="btn sm ghost icon" class:active={limFor === c.name} title="Лимиты: память, процессор" onclick={() => openLimits(c.name)}><SlidersHorizontal size={13} /></button>
                <button class="btn sm ghost icon" class:active={logsFor === c.name} title="Логи" onclick={() => showLogs(c.name)}><ScrollText size={13} /></button>
                <button class="btn sm ghost icon danger" title="Удалить контейнер" onclick={() => ask('remove', c.name, `Удалить контейнер «${c.name}»? ${c.state === 'running' ? 'Он работает и будет остановлен. ' : ''}Данные внутри контейнера пропадут, тома и образ останутся.`)} disabled={!!acting}><Trash2 size={13} /></button>
              </div></td>
            </tr>
            {#if confirm && confirm.target === c.name && confirm.action === 'remove'}
              <tr><td colspan="7"><div class="confirm"><span>{confirm.text}</span><button class="btn sm" onclick={() => (confirm = null)}>Отмена</button><button class="btn sm danger" onclick={() => run('remove', c.name)}>Удалить</button></div></td></tr>
            {/if}
            {#if limFor === c.name}
              <tr><td colspan="7">
                <div class="logs">
                  <div class="logshead"><span class="muted small">сколько ресурсов сервера может занять · {c.name}</span><button class="btn sm ghost" onclick={() => openLimits(c.name)}>скрыть</button></div>
                  {#if limBusy}
                    <div class="spinner sm"></div>
                  {:else if limErr}
                    <p class="bad small selectable limpad">{limErr}</p>
                  {:else if lim}
                    {@const used = usedMB(c.mem)}
                    <div class="limgrid">
                      <div class="lim">
                        <label class="limtitle"><input type="checkbox" bind:checked={form.memOn} /> Ограничить память</label>
                        {#if form.memOn}
                          <div class="limrow">
                            <input class="mono" type="number" min="1" step="any" bind:value={form.mem} aria-label="Лимит памяти" />
                            <select bind:value={form.unit} aria-label="Единица"><option value="mb">МБ</option><option value="gb">ГБ</option></select>
                          </div>
                          <label class="limsub"><span class="muted small">Подкачка с диска, когда память кончилась</span>
                            <select bind:value={form.swap}>
                              <option value="none">не давать</option>
                              <option value="same">ещё столько же</option>
                              <option value="free">без ограничения</option>
                              {#if lim.limits.memory_mb > 0 && lim.limits.swap_mb > 0 && lim.limits.swap_mb !== lim.limits.memory_mb}<option value="keep">как сейчас: {fmtMB(lim.limits.swap_mb)}</option>{/if}
                            </select>
                          </label>
                        {:else}
                          <p class="muted small">Без лимита: может занять всю память сервера.</p>
                        {/if}
                        <p class="muted small">{[used > 0 ? `Сейчас занято ${fmtMB(Math.round(used))}.` : '', lim.host_mem_mb > 0 ? `На сервере всего ${fmtMB(lim.host_mem_mb)}.` : ''].join(' ')}</p>
                        {#if form.memOn && memMB >= 6 && used > memMB}
                          <p class="warn small">Контейнер сейчас занимает больше. Система начнёт отбирать у него память и может завершить его процессы.</p>
                        {/if}
                      </div>
                      <div class="lim">
                        <label class="limtitle"><input type="checkbox" bind:checked={form.cpuOn} /> Ограничить процессор</label>
                        {#if form.cpuOn}
                          <div class="limrow">
                            <input class="mono" type="number" min="0.01" max={lim.host_cpus || undefined} step="0.25" bind:value={form.cpus} aria-label="Лимит процессора" />
                            <span class="muted small">{lim.host_cpus > 0 ? `из ${lim.host_cpus} на сервере` : 'ядер'}</span>
                          </div>
                          <p class="muted small">1 — одно ядро целиком, 0.5 — половина ядра.</p>
                        {:else}
                          <p class="muted small">{`Без лимита: может занять все ядра сервера${lim.host_cpus > 0 ? ` (${lim.host_cpus})` : ''}.`}</p>
                        {/if}
                      </div>
                      <div class="lim">
                        <label class="limtitle"><input type="checkbox" bind:checked={form.pidsOn} /> Ограничить число процессов</label>
                        {#if form.pidsOn}
                          <div class="limrow">
                            <input class="mono" type="number" min="1" step="1" bind:value={form.pids} aria-label="Лимит процессов" />
                            <span class="muted small">одновременно</span>
                          </div>
                        {:else}
                          <p class="muted small">Без лимита.</p>
                        {/if}
                        <p class="muted small">Защищает сервер, если программа в контейнере начнёт без остановки запускать новые процессы.</p>
                      </div>
                    </div>
                    {#if lim.coolify?.can}
                      <div class="limpad coolify">
                        <label class="limtitle"><input type="checkbox" bind:checked={coolifyOn} /> Записать эти лимиты и в Coolify</label>
                        <p class="muted small">Этот контейнер создаёт Coolify и при каждом деплое собирает его заново со своими лимитами. С галочкой те же числа попадут в настройки приложения в Coolify и останутся после деплоя. Без неё лимиты продержатся только до следующего деплоя.</p>
                        <p class="muted small">{`В Coolify сейчас записано: память ${coolifyText(lim.coolify.memory)}, процессор ${coolifyText(lim.coolify.cpus)}.`}{lim.coolify.same ? ' Это совпадает с контейнером.' : ''}</p>
                        {#if form.pidsOn}<p class="warn small">Лимит числа процессов Coolify не хранит: после деплоя он сбросится.</p>{/if}
                      </div>
                    {:else if lim.managed === 'coolify'}
                      <p class="warn small limpad">{lim.coolify?.why || 'Этот контейнер создаёт Coolify: после следующего деплоя лимиты вернутся к тем, что заданы в Coolify.'}</p>
                    {:else if lim.managed}
                      <p class="warn small limpad">Этот контейнер создан через Docker Compose. Когда его пересоздадут (<span class="mono">docker compose up</span>), лимиты вернутся к тем, что записаны в файле compose. Чтобы изменение осталось надолго, укажите те же числа и там.</p>
                    {/if}
                    <div class="limfoot">
                      <span class="small {limProblem ? 'bad' : 'muted'}">{limProblem || 'Применяется сразу, контейнер не перезапускается.'}</span>
                      <button class="btn sm" onclick={() => openLimits(c.name)} disabled={limSaving}>Отмена</button>
                      <button class="btn sm primary" onclick={() => saveLimits(c.name)} disabled={!limCanSave || !!limProblem || limSaving}>{limSaving ? 'Сохраняю…' : 'Сохранить'}</button>
                    </div>
                  {/if}
                </div>
              </td></tr>
            {/if}
            {#if logsFor === c.name}
              <tr><td colspan="7">
                <div class="logs">
                  <div class="logshead"><span class="muted small">последние 300 строк · {c.name}</span><button class="btn sm ghost" onclick={() => showLogs(c.name)}>скрыть</button></div>
                  {#if logsBusy}<div class="spinner sm"></div>{:else}<pre class="selectable">{logs}</pre>{/if}
                </div>
              </td></tr>
            {/if}
          {/each}
        </tbody>
      </table>
      </div>
    {/if}
    {#if confirm?.action === 'prune-containers'}
      <div class="confirm"><span>{confirm.text}</span><button class="btn sm" onclick={() => (confirm = null)}>Отмена</button><button class="btn sm danger" onclick={() => run('prune-containers')}>Удалить</button></div>
    {/if}
  </div>

  <div class="card fade-in">
    <div class="cardhead">
      <h3><Box size={15} /> Образы</h3>
      <button class="btn sm ghost" onclick={() => ask('prune-images', '', 'Удалить образы, которые не нужны ни одному контейнеру и не имеют тега? Освобождает место; нужные образы не трогаются.')} disabled={!!acting}><Eraser size={13} /> убрать неиспользуемые</button>
    </div>
    {#if view.images.length === 0}
      <p class="muted">Образов нет.</p>
    {:else}
      <table class="table compact">
        <thead><tr><th>Образ</th><th>Тег</th><th>ID</th><th>Размер</th><th>Создан</th><th></th></tr></thead>
        <tbody>
          {#each view.images as im (im.id + im.repo + im.tag)}
            <tr>
              <td class="mono"><b>{im.repo}</b></td>
              <td class="mono muted">{im.tag}</td>
              <td class="mono muted small">{im.id}</td>
              <td class="mono">{im.size}</td>
              <td class="muted">{im.created}</td>
              <td class="actions"><button class="btn sm ghost icon danger" title="Удалить образ" onclick={() => ask('rmi', im.id, `Удалить образ ${im.repo}:${im.tag}? Если его использует контейнер, Docker откажет.`)} disabled={!!acting}><Trash2 size={13} /></button></td>
            </tr>
            {#if confirm && confirm.action === 'rmi' && confirm.target === im.id}
              <tr><td colspan="6"><div class="confirm"><span>{confirm.text}</span><button class="btn sm" onclick={() => (confirm = null)}>Отмена</button><button class="btn sm danger" onclick={() => run('rmi', im.id)}>Удалить</button></div></td></tr>
            {/if}
          {/each}
        </tbody>
      </table>
    {/if}
    {#if confirm?.action === 'prune-images'}
      <div class="confirm"><span>{confirm.text}</span><button class="btn sm" onclick={() => (confirm = null)}>Отмена</button><button class="btn sm danger" onclick={() => run('prune-images')}>Удалить</button></div>
    {/if}
  </div>
  <p class="muted small" style="margin-top:12px">Каждое действие записывается в «Журнал». Лимиты памяти и процессора меняются кнопкой с ползунками в строке контейнера. Загрузка образов и запуск новых контейнеров пока делаются в «Терминале».</p>
{/if}

<style>
  .head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    margin-bottom: 14px;
  }
  .card + .card {
    margin-top: 14px;
  }
  .cardhead {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    margin-bottom: 8px;
  }
  .cardhead h3 {
    display: flex;
    align-items: center;
    gap: 8px;
    margin: 0;
  }
  .wide {
    min-width: 780px;
  }
  .wide td {
    padding-top: 8px;
    padding-bottom: 8px;
    vertical-align: middle;
  }
  .wide tbody tr:hover td {
    background: var(--bg-2);
  }
  /* The shared .table lets every cell break anywhere, which squeezed the
     narrow columns into one-character lines. Only long names/images/ports
     may wrap here; numbers and buttons keep their width. */
  .nowrap {
    white-space: nowrap;
    overflow-wrap: normal;
  }
  .name {
    min-width: 170px;
  }
  .image {
    min-width: 150px;
  }
  .ports {
    min-width: 90px;
    max-width: 240px;
  }
  .num {
    text-align: right;
    font-variant-numeric: tabular-nums;
  }
  .mem {
    min-width: 120px;
  }
  .memline {
    display: flex;
    align-items: baseline;
    gap: 6px;
  }
  .bar {
    height: 4px;
    margin-top: 5px;
    border-radius: 999px;
    background: var(--bg-3);
    overflow: hidden;
  }
  .bar i {
    display: block;
    height: 100%;
    border-radius: 999px;
    background: var(--accent);
  }
  .bar i.warm {
    background: var(--amber);
  }
  .bar i.hot {
    background: var(--rose);
  }
  .dimrow td {
    opacity: 0.75;
  }
  .actions {
    width: 1%;
    white-space: nowrap;
    overflow-wrap: normal;
    text-align: right;
  }
  .acts {
    display: inline-flex;
    align-items: center;
    justify-content: flex-end;
    gap: 2px;
  }
  /* Without this the narrow column squeezes the buttons until their icons
     have no width at all. */
  .acts .btn {
    flex: none;
  }
  .acts .btn :global(svg) {
    flex: none;
  }
  .actions .btn.active {
    color: var(--accent);
  }
  .actions .btn.danger:hover {
    color: var(--rose);
  }
  .small {
    font-size: 12px;
  }
  .confirm {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 8px 10px;
    margin-top: 8px;
    border: 1px solid var(--rose);
    border-radius: var(--radius);
    background: var(--rose-bg);
    font-size: 12.5px;
  }
  .confirm span {
    flex: 1;
  }
  .logs {
    margin: 6px 0 10px;
    border: 1px solid var(--border);
    border-radius: var(--radius);
    background: var(--bg-0);
  }
  .logshead {
    display: flex;
    justify-content: space-between;
    align-items: center;
    padding: 4px 10px;
    border-bottom: 1px solid var(--border);
  }
  .limgrid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(230px, 1fr));
    gap: 10px;
    padding: 12px;
  }
  .lim {
    display: flex;
    flex-direction: column;
    gap: 8px;
    min-width: 0;
    padding: 12px;
    border: 1px solid var(--border);
    border-radius: var(--radius);
    background: var(--bg-1);
  }
  .lim p {
    margin: 0;
    line-height: 1.45;
  }
  .limtitle {
    display: flex;
    align-items: center;
    gap: 8px;
    font-weight: 600;
    cursor: pointer;
  }
  .limrow {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .limrow input {
    width: 110px;
  }
  .limsub {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .limpad {
    margin: 0;
    padding: 0 12px 12px;
    line-height: 1.45;
  }
  .coolify {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .coolify p {
    margin: 0;
  }
  .limfoot {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 10px 12px;
    border-top: 1px solid var(--border);
  }
  .limfoot span {
    flex: 1;
  }
  pre {
    margin: 0;
    padding: 10px;
    max-height: 360px;
    overflow: auto;
    font-size: 11.5px;
    line-height: 1.45;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .empty {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 10px;
    min-height: 320px;
    text-align: center;
  }
  .spinner {
    width: 26px;
    height: 26px;
    border-radius: 50%;
    border: 3px solid var(--bg-3);
    border-top-color: var(--accent);
    animation: spin 0.9s linear infinite;
  }
  .spinner.sm {
    width: 16px;
    height: 16px;
    border-width: 2px;
    margin: 10px;
  }
  @keyframes spin {
    to {
      transform: rotate(360deg);
    }
  }
</style>
