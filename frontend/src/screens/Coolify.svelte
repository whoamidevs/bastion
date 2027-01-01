<script lang="ts">
  import { glide } from '../lib/motion';
  import type { desktop } from '../../wailsjs/go/models';
  import { api } from '../lib/events';
  import { toast, errText } from '../lib/state.svelte';
  import { keychainIn, keychainFrom } from '../lib/platform';
  import { BrowserOpenURL } from '../../wailsjs/runtime/runtime';
  import Waiting from '../components/Waiting.svelte';
  import Resource from './coolify/Resource.svelte';
  import Projects from './coolify/Projects.svelte';
  import Servers from './coolify/Servers.svelte';
  import Create from './coolify/Create.svelte';
  import Access from './coolify/Access.svelte';
  import CopyStores from './coolify/CopyStores.svelte';
  import Shared from './coolify/Shared.svelte';
  import Notifications from './coolify/Notifications.svelte';
  import Team from './coolify/Team.svelte';
  import type { Kind } from '../lib/coolify';
  import { RefreshCw, Play, Square, RotateCw, Rocket, ScrollText, KeyRound, AppWindow, Database, Boxes, ExternalLink, Hammer, Plus, FolderTree, Server as ServerIcon, LayoutList, Archive, Braces, Bell, Users } from 'lucide-svelte';

  let { server }: { server: desktop.ServerView } = $props();

  type Res = desktop.CoolifyResource;
  let view = $state<desktop.CoolifyView | null>(null);
  let busy = $state(false);
  let stale = $state(false); // the last quiet refresh failed, the old list is shown
  let loadedFor = $state('');
  let acting = $state(''); // "<action>:<uuid>" while a command runs
  let confirm = $state<{ action: string; res: Res; text: string; button: string } | null>(null);
  let token = $state('');
  let savingToken = $state(false);
  let changeToken = $state(false);
  // What the tab shows: the list of resources, projects or servers; one
  // resource opened in full; the form that creates a new one.
  type Section = 'resources' | 'projects' | 'servers' | 'access' | 'copies' | 'vars' | 'notify' | 'team';
  const sections: [Section, string, any][] = [['resources', 'Приложения и сервисы', LayoutList], ['projects', 'Проекты', FolderTree], ['servers', 'Серверы', ServerIcon], ['access', 'Ключи и репозитории', KeyRound], ['copies', 'Хранилища копий', Archive], ['vars', 'Общие переменные', Braces], ['notify', 'Уведомления', Bell], ['team', 'Команда и журнал', Users]];
  let section = $state<Section>('resources');
  let opened = $state<{ kind: Kind; uuid: string; name: string } | null>(null);
  let creating = $state(false);
  // Panel under a row: an application's output or the progress of a deploy.
  let panel = $state<{ uuid: string; kind: 'logs' | 'deploy'; deploy?: string; title: string; text: string; status?: string; busy: boolean } | null>(null);

  const groups = $derived([
    { kind: 'application', title: 'Приложения', icon: AppWindow },
    { kind: 'database', title: 'Базы данных', icon: Database },
    { kind: 'service', title: 'Сервисы', icon: Boxes },
  ].map((g) => ({ ...g, items: (view?.resources ?? []).filter((r) => r.kind === g.kind) })).filter((g) => g.items.length > 0));
  const needToken = $derived(!!view && view.installed && view.problem !== 'curl' && (!view.has_token || view.problem === 'token' || changeToken));

  async function load(quiet = false) {
    if (!quiet) busy = true;
    try {
      const id = server.ID;
      const v = await api.Coolify(id);
      if (id !== server.ID) return;
      // A refresh nobody asked for must not take away what is open: a form
      // would lose everything typed into it.
      stale = quiet && loadedFor === id && !!view?.ok && !v.ok && (!!opened || creating || section !== 'resources' || v.problem === 'busy' || v.problem === 'down');
      if (stale) return;
      view = v;
      loadedFor = id;
    } catch (e) {
      if (!quiet) toast('error', errText(e));
    } finally {
      busy = false;
    }
  }

  async function saveToken() {
    savingToken = true;
    try {
      await api.CoolifySetToken(server.ID, token);
      token = '';
      changeToken = false;
      await load();
    } catch (e) {
      toast('error', errText(e), 8000);
    } finally {
      savingToken = false;
    }
  }
  let minting = $state(false);
  async function createToken() {
    minting = true;
    try {
      await api.CoolifyCreateToken(server.ID);
      token = '';
      changeToken = false;
      toast('ok', `Токен создан и сохранён ${keychainIn}.`);
      await load();
    } catch (e) {
      toast('error', errText(e), 12000);
    } finally {
      minting = false;
    }
  }
  async function forgetToken() {
    try {
      await api.CoolifyForgetToken(server.ID);
      changeToken = false;
      panel = null;
      await load();
    } catch (e) {
      toast('error', errText(e));
    }
  }

  const done: Record<string, string> = {
    start: 'Coolify запускает',
    stop: 'Coolify останавливает',
    restart: 'Coolify перезапускает',
    deploy: 'Деплой поставлен в очередь:',
    rebuild: 'Пересборка поставлена в очередь:',
  };
  async function run(action: string, r: Res) {
    confirm = null;
    acting = `${action}:${r.uuid}`;
    try {
      const dep = await api.CoolifyAction(server.ID, r.kind, r.uuid, action);
      toast('ok', `${done[action]} «${r.name}».`);
      if (dep) void showDeploy(r.uuid, dep, r.name);
      else if (action !== 'deploy' && action !== 'rebuild') setTimeout(() => void load(true), 3000);
      await load(true);
    } catch (e) {
      toast('error', errText(e), 9000);
    } finally {
      acting = '';
    }
  }

  async function showLogs(r: Res) {
    if (panel?.uuid === r.uuid && panel.kind === 'logs') {
      panel = null;
      return;
    }
    panel = { uuid: r.uuid, kind: 'logs', title: `последние 200 строк · ${r.name}`, text: '', busy: true };
    try {
      const text = (await api.CoolifyLogs(server.ID, r.uuid, 200)) || '(вывода нет)';
      if (panel?.uuid === r.uuid && panel.kind === 'logs') panel = { ...panel, text, busy: false };
    } catch (e) {
      if (panel?.uuid === r.uuid && panel.kind === 'logs') panel = { ...panel, text: errText(e), busy: false };
    }
  }

  const depEnded = (s?: string) => !!s && ['finished', 'failed', 'cancelled-by-user', 'cancelled'].includes(s);
  async function showDeploy(uuid: string, deploy: string, name: string) {
    panel = { uuid, kind: 'deploy', deploy, title: `ход деплоя · ${name}`, text: '', busy: true };
    await pollDeploy();
  }
  async function pollDeploy() {
    const p = panel;
    if (!p || p.kind !== 'deploy' || !p.deploy) return;
    try {
      const d = await api.CoolifyDeployLog(server.ID, p.deploy);
      if (panel?.deploy !== p.deploy) return;
      const was = panel.status;
      panel = { ...panel, text: d.log || '(Coolify пока ничего не написал)', status: d.status, busy: false };
      if (depEnded(d.status) && !depEnded(was)) void load(true);
    } catch (e) {
      if (panel?.deploy === p.deploy) panel = { ...panel, text: errText(e), busy: false, status: 'failed' };
    }
  }

  function stateClass(s: string) {
    return s === 'running' ? 'mint' : s === 'starting' ? 'sky' : s === 'degraded' ? 'amber' : 'dim';
  }
  function stateLabel(r: Res) {
    const base = r.state === 'running' ? 'работает' : r.state === 'stopped' ? 'остановлен' : r.state === 'starting' ? 'запускается' : r.state === 'degraded' ? 'работает частично' : r.status || 'неизвестно';
    return r.state === 'running' && r.health === 'unhealthy' ? 'работает, проверка не проходит' : base;
  }
  function depLabel(s?: string) {
    return s === 'queued' ? 'в очереди' : s === 'in_progress' ? 'идёт' : s === 'finished' ? 'готово' : s === 'failed' ? 'ошибка' : s?.startsWith('cancelled') ? 'отменён' : s || '';
  }
  function depClass(s?: string) {
    return s === 'finished' ? 'mint' : s === 'failed' ? 'rose' : s?.startsWith('cancelled') ? 'dim' : 'sky';
  }

  $effect(() => {
    if (server.state === 'online' && loadedFor !== server.ID) void load();
    if (server.state !== 'online') {
      loadedFor = '';
      view = null;
      panel = null;
      opened = null;
      creating = false;
    }
  });
  // Statuses change on their own (deploys, health checks): refresh quietly.
  $effect(() => {
    if (server.state !== 'online') return;
    const t = setInterval(() => {
      if (!document.hidden && view?.ok && !busy && !acting && !confirm && !opened && !creating && section === 'resources') void load(true);
    }, 20000);
    const d = setInterval(() => {
      if (panel?.kind === 'deploy' && !depEnded(panel.status)) void pollDeploy();
    }, 4000);
    return () => (clearInterval(t), clearInterval(d));
  });
</script>

{#if server.state !== 'online'}
  <Waiting {server} text="Coolify показывается, когда сервер подключён." />
{:else if !view}
  <div class="empty fade-in"><div class="spinner"></div><p>Спрашиваю Coolify…</p></div>
{:else if !view.installed}
  <div class="empty fade-in">
    <p>Coolify на этом сервере не найден.</p>
    <button class="btn ghost" onclick={() => load()} disabled={busy}><RefreshCw size={13} class={busy ? 'spin' : ''} /> проверить снова</button>
  </div>
{:else if view.problem === 'curl'}
  <div class="empty fade-in">
    <p>На сервере нет программы curl, а Bastion Terminal обращается к Coolify через неё.</p>
    <p class="muted small">Поставьте её в «Терминале»: <span class="mono">apt-get install -y curl</span></p>
    <button class="btn ghost" onclick={() => load()} disabled={busy}><RefreshCw size={13} class={busy ? 'spin' : ''} /> проверить снова</button>
  </div>
{:else if needToken}
  <div class="card setup fade-in">
    <h3><KeyRound size={15} /> Доступ к Coolify</h3>
    {#if view.problem === 'token'}
      <p class="bad">Coolify не принял сохранённый токен: он отозван или введён с ошибкой. Создайте новый.</p>
    {:else}
      <p>Чтобы управлять приложениями отсюда, Bastion Terminal нужен токен — ключ доступа к Coolify.</p>
    {/if}
    <div class="row tokenrow">
      <button class="btn primary" onclick={createToken} disabled={minting || savingToken}><KeyRound size={14} /> {minting ? 'Создаю токен…' : 'Создать токен автоматически'}</button>
      {#if changeToken}<button class="btn" onclick={() => ((changeToken = false), (token = ''))} disabled={minting}>Отмена</button>{/if}
    </div>
    <p class="muted small">Bastion Terminal через ваше SSH-соединение попросит сам Coolify выпустить токен с именем «Bastion Terminal» для его первого администратора и включит в Coolify доступ по API, если он выключен. У токена будут полные права: читать настройки и секреты, менять, удалять и деплоить — без них управлять всем отсюда нельзя. Прежний токен «Bastion Terminal» будет отозван. Новый сразу попадёт в хранилище, копировать ничего не нужно. Отозвать его можно в панели Coolify, в разделе «Keys &amp; Tokens».</p>
    <details>
      <summary class="muted small">Или создать токен самому и вставить</summary>
      <ol class="muted">
        <li>Откройте панель Coolify в браузере.</li>
        <li>В меню слева выберите «Keys &amp; Tokens», затем «API tokens».</li>
        <li>Если там написано, что API выключен, включите «API Access» в настройках Coolify.</li>
        <li>Создайте токен со всеми правами (<span class="mono">read</span>, <span class="mono">read:sensitive</span>, <span class="mono">write</span>, <span class="mono">delete</span>, <span class="mono">deploy</span>) и скопируйте его: Coolify показывает токен один раз.</li>
      </ol>
      <div class="row tokenrow">
        <input class="mono" type="password" placeholder="токен Coolify" autocomplete="off" bind:value={token} onkeydown={(e) => e.key === 'Enter' && token.trim() && saveToken()} />
        <button class="btn" onclick={saveToken} disabled={!token.trim() || savingToken || minting}>{savingToken ? 'Проверяю…' : 'Сохранить'}</button>
      </div>
    </details>
    <p class="muted small">Токен хранится {keychainIn}, на сервер и в файлы Bastion Terminal он не записывается. Запросы к Coolify идут с самого сервера через ваше SSH-соединение, поэтому панель не обязана быть доступна из интернета.</p>
    {#if view.has_token}<button class="btn sm ghost" onclick={forgetToken}>удалить сохранённый токен {keychainFrom}</button>{/if}
  </div>
{:else if !view.ok}
  <div class="empty fade-in">
    {#if view.problem === 'disabled'}
      <p>В Coolify выключен доступ по API.</p>
      <p class="muted small" style="max-width:560px">Откройте панель Coolify, зайдите в настройки и включите «API Access». После этого нажмите «проверить снова».</p>
    {:else if view.problem === 'forbidden'}
      <p>Coolify отказал этому токену.</p>
      <p class="muted small" style="max-width:560px">У токена не хватает прав, либо в Coolify задан список разрешённых адресов для API. Создайте токен с правами read, write и deploy.</p>
    {:else if view.problem === 'busy'}
      <p>Coolify получил слишком много запросов за минуту.</p>
      <p class="muted small" style="max-width:560px">Он принимает не больше 200 в минуту. Подождите минуту и нажмите «проверить снова».</p>
    {:else}
      <p>Coolify не отвечает.</p>
      <p class="muted small" style="max-width:560px">Возможно, его контейнер остановлен или перезапускается. Посмотреть можно во вкладке Docker: контейнер называется coolify.</p>
    {/if}
    {#if view.error}<p class="bad small selectable mono" style="max-width:620px">{view.error}</p>{/if}
    <div class="row">
      <button class="btn" onclick={() => load()} disabled={busy}><RefreshCw size={13} class={busy ? 'spin' : ''} /> проверить снова</button>
      <button class="btn ghost" onclick={() => (changeToken = true)}>сменить токен</button>
    </div>
  </div>
{:else if opened}
  {#key opened.uuid}
    <Resource server={server.ID} kind={opened.kind} uuid={opened.uuid} name={opened.name} onclose={() => ((opened = null), void load(true))} onchanged={() => void load(true)} onopen={(uuid, name) => opened && (opened = { kind: opened.kind, uuid, name })} />
  {/key}
{:else if creating}
  <Create
    server={server.ID}
    onclose={() => (creating = false)}
    oncreated={(kind, uuid, name) => {
      creating = false;
      section = 'resources';
      if (uuid) opened = { kind, uuid, name };
      void load(true);
    }}
  />
{:else}
  <div class="head fade-in">
    <p class="muted">Coolify {view.version} · {view.resources.length === 0 ? 'ресурсов нет' : `ресурсов ${view.resources.length}, работает ${view.resources.filter((r) => r.state === 'running').length}`}</p>
    <div class="row">
      <button class="btn sm primary" onclick={() => (creating = true)}><Plus size={13} /> создать</button>
      <button class="btn sm ghost" onclick={() => (changeToken = true)}><KeyRound size={13} /> токен</button>
      <button class="btn sm ghost" onclick={() => load()} disabled={busy}><RefreshCw size={13} class={busy ? 'spin' : ''} /> обновить</button>
    </div>
  </div>
  {#if stale}<p class="warn small">Coolify сейчас не отвечает, поэтому показано то, что было известно раньше.</p>{/if}
  {#if !view.full_token}
    <div class="cf-confirm calm fade-in">
      <span>Этот токен создан с неполными правами или вставлен вручную. Удаление, логи и значения переменных могут не работать. Создайте токен с полными правами — прежний токен «Bastion Terminal» будет отозван.</span>
      <button class="btn sm primary" onclick={createToken} disabled={minting}>{minting ? 'Создаю…' : 'Выдать полный доступ'}</button>
    </div>
  {/if}
  <nav class="cf-subnav fade-in" use:glide>
    {#each sections as [id, label, Icon]}<button class="cf-sub" class:active={section === id} onclick={() => (section = id)}><Icon size={14} /> {label}</button>{/each}
  </nav>

  {#if section === 'projects'}
    <Projects server={server.ID} />
  {:else if section === 'servers'}
    <Servers server={server.ID} />
  {:else if section === 'access'}
    <Access server={server.ID} />
  {:else if section === 'copies'}
    <CopyStores server={server.ID} />
  {:else if section === 'vars'}
    <Shared server={server.ID} />
  {:else if section === 'notify'}
    <Notifications server={server.ID} />
  {:else if section === 'team'}
    <Team server={server.ID} />
  {:else}
  {#if view.deployments.length > 0}
    <div class="card fade-in">
      <div class="cardhead"><h3><Rocket size={15} /> Деплои сейчас</h3></div>
      <table class="table compact">
        <tbody>
          {#each view.deployments as d (d.uuid)}
            <tr>
              <td><b>{d.app || d.uuid}</b>{#if d.commit}<div class="muted small">{d.commit}</div>{/if}</td>
              <td class="nowrap"><span class="pill {depClass(d.status)}">{depLabel(d.status)}</span></td>
              <td class="actions"><button class="btn sm ghost" onclick={() => showDeploy(d.uuid, d.uuid, d.app || d.uuid)}><ScrollText size={13} /> ход</button></td>
            </tr>
            {#if panel?.kind === 'deploy' && panel.uuid === d.uuid}
              <tr><td colspan="3">{@render panelBox()}</td></tr>
            {/if}
          {/each}
        </tbody>
      </table>
    </div>
  {/if}

  {#if groups.length === 0}
    <div class="card fade-in"><p class="muted">В Coolify пока нет ни приложений, ни баз, ни сервисов. Нажмите «создать», чтобы добавить первое.</p></div>
  {/if}

  {#each groups as g (g.kind)}
    <div class="card fade-in">
      <div class="cardhead"><h3><g.icon size={15} /> {g.title}</h3></div>
      <div class="table-wrap">
        <table class="table compact wide">
          <thead><tr><th>Имя</th><th>Состояние</th><th>Адрес</th><th></th></tr></thead>
          <tbody>
            {#each g.items as r (r.uuid)}
              <tr class:dimrow={r.state === 'stopped'}>
                <td class="name"><button class="open" onclick={() => (opened = { kind: r.kind as Kind, uuid: r.uuid, name: r.name })} title="Открыть настройки, переменные, логи"><b>{r.name}</b></button>{#if r.detail}<div class="muted small mono">{r.detail}</div>{/if}</td>
                <td class="nowrap"><span class="pill {stateClass(r.state)}">{stateLabel(r)}</span></td>
                <td class="url">{#if r.url}<button class="link mono small" onclick={() => BrowserOpenURL(r.url!)} title="Открыть в браузере">{r.url.replace(/^https?:\/\//, '')} <ExternalLink size={11} /></button>{:else}<span class="muted">—</span>{/if}</td>
                <td class="actions"><div class="acts">
                  {#if r.state === 'stopped'}
                    <button class="btn sm ghost icon" title="Запустить" onclick={() => run('start', r)} disabled={!!acting}><Play size={13} /></button>
                  {:else}
                    <button class="btn sm ghost icon" title="Остановить" onclick={() => (confirm = { action: 'stop', res: r, text: `Остановить «${r.name}»? Он перестанет отвечать, пока вы не запустите его снова.`, button: 'Остановить' })} disabled={!!acting}><Square size={13} /></button>
                    <button class="btn sm ghost icon" title="Перезапустить" onclick={() => run('restart', r)} disabled={!!acting}><RotateCw size={13} class={acting === `restart:${r.uuid}` ? 'spin' : ''} /></button>
                  {/if}
                  {#if r.kind === 'application'}
                    <button class="btn sm ghost icon" title="Деплой: собрать свежую версию и заменить работающую" onclick={() => (confirm = { action: 'deploy', res: r, text: `Запустить деплой «${r.name}»? Coolify соберёт свежую версию и заменит ею работающую.`, button: 'Запустить деплой' })} disabled={!!acting}><Rocket size={13} /></button>
                    <button class="btn sm ghost icon" title="Пересобрать с нуля, без кэша" onclick={() => (confirm = { action: 'rebuild', res: r, text: `Пересобрать «${r.name}» с нуля, без кэша? Это дольше обычного деплоя.`, button: 'Пересобрать' })} disabled={!!acting}><Hammer size={13} /></button>
                    <button class="btn sm ghost icon" class:active={panel?.uuid === r.uuid && panel.kind === 'logs'} title="Логи" onclick={() => showLogs(r)}><ScrollText size={13} /></button>
                  {/if}
                </div></td>
              </tr>
              {#if confirm && confirm.res.uuid === r.uuid}
                <tr><td colspan="4"><div class="confirm" class:calm={confirm.action !== 'stop'}><span>{confirm.text}</span><button class="btn sm" onclick={() => (confirm = null)}>Отмена</button><button class="btn sm {confirm.action === 'stop' ? 'danger' : 'primary'}" onclick={() => confirm && run(confirm.action, confirm.res)}>{confirm.button}</button></div></td></tr>
              {/if}
              {#if panel && panel.uuid === r.uuid}
                <tr><td colspan="4">{@render panelBox()}</td></tr>
              {/if}
            {/each}
          </tbody>
        </table>
      </div>
    </div>
  {/each}
  <p class="muted small" style="margin-top:12px">Нажмите на название, чтобы открыть настройки, переменные окружения, деплои и логи. Каждое действие записывается в «Журнал».</p>
  {/if}
{/if}

{#snippet panelBox()}
  {#if panel}
    <div class="logs">
      <div class="logshead">
        <span class="muted small">{panel.title}</span>
        {#if panel.kind === 'deploy' && panel.status}<span class="pill {depClass(panel.status)}">{depLabel(panel.status)}</span>{/if}
        <span class="grow"></span>
        <button class="btn sm ghost" onclick={() => (panel = null)}>скрыть</button>
      </div>
      {#if panel.busy}<div class="spinner sm"></div>{:else}<pre class="selectable">{panel.text}</pre>{/if}
    </div>
  {/if}
{/snippet}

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
    margin-bottom: 8px;
  }
  .card h3 {
    display: flex;
    align-items: center;
    gap: 8px;
    margin: 0;
  }
  .setup {
    max-width: 720px;
    display: flex;
    flex-direction: column;
    gap: 10px;
    align-items: flex-start;
  }
  .setup p,
  .setup ol {
    margin: 0;
    line-height: 1.5;
  }
  .setup ol {
    padding-left: 20px;
  }
  details {
    width: 100%;
  }
  summary {
    cursor: pointer;
  }
  details ol {
    margin: 8px 0 10px;
  }
  .tokenrow {
    width: 100%;
    gap: 8px;
  }
  .tokenrow input {
    flex: 1;
    min-width: 0;
  }
  .wide {
    min-width: 640px;
  }
  .wide td {
    padding-top: 8px;
    padding-bottom: 8px;
    vertical-align: middle;
  }
  .wide tbody tr:hover td {
    background: var(--bg-2);
  }
  .nowrap {
    white-space: nowrap;
    overflow-wrap: normal;
  }
  .name {
    min-width: 180px;
  }
  .url {
    min-width: 140px;
  }
  .open {
    text-align: left;
  }
  .open:hover b {
    color: var(--accent);
    text-decoration: underline;
  }
  .link {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    color: var(--accent);
    text-align: left;
    overflow-wrap: anywhere;
  }
  .link:hover {
    text-decoration: underline;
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
  .small {
    font-size: 12px;
  }
  .confirm {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 8px 10px;
    border: 1px solid var(--rose);
    border-radius: var(--radius);
    background: var(--rose-bg);
    font-size: 12.5px;
  }
  .confirm.calm {
    border-color: var(--border);
    background: var(--bg-2);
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
    gap: 8px;
    align-items: center;
    padding: 4px 10px;
    border-bottom: 1px solid var(--border);
  }
  .grow {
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
