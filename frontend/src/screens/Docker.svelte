<script lang="ts">
  import type { desktop } from '../../wailsjs/go/models';
  import { api } from '../lib/events';
  import { app, toast, errText } from '../lib/state.svelte';
  import Waiting from '../components/Waiting.svelte';
  import { RefreshCw, Play, Square, RotateCw, Pause, Trash2, ScrollText, Container, Box, Eraser } from 'lucide-svelte';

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
                <button class="btn sm ghost icon" class:active={logsFor === c.name} title="Логи" onclick={() => showLogs(c.name)}><ScrollText size={13} /></button>
                <button class="btn sm ghost icon danger" title="Удалить контейнер" onclick={() => ask('remove', c.name, `Удалить контейнер «${c.name}»? ${c.state === 'running' ? 'Он работает и будет остановлен. ' : ''}Данные внутри контейнера пропадут, тома и образ останутся.`)} disabled={!!acting}><Trash2 size={13} /></button>
              </div></td>
            </tr>
            {#if confirm && confirm.target === c.name && confirm.action === 'remove'}
              <tr><td colspan="7"><div class="confirm"><span>{confirm.text}</span><button class="btn sm" onclick={() => (confirm = null)}>Отмена</button><button class="btn sm danger" onclick={() => run('remove', c.name)}>Удалить</button></div></td></tr>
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
  <p class="muted small" style="margin-top:12px">Каждое действие записывается в «Журнал». Загрузка образов и запуск новых контейнеров пока делаются в «Терминале».</p>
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
