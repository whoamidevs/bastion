<script lang="ts">
  import { glide } from '../../lib/motion';
  import { api } from '../../lib/events';
  import { cf, kindPath, query, stateOf, stateClass, stateLabel, type Kind } from '../../lib/coolify';
  import { toast, errText } from '../../lib/state.svelte';
  import { BrowserOpenURL } from '../../../wailsjs/runtime/runtime';
  import { resourceGroups, readField, encodeFields, partGroups } from '../../lib/coolify-fields';
  import Fields, { initial, changes } from './Fields.svelte';
  import SettingsForm from './SettingsForm.svelte';
  import Storages from './Storages.svelte';
  import Tasks from './Tasks.svelte';
  import Previews from './Previews.svelte';
  import Manage from './Manage.svelte';
  import Restore from './Restore.svelte';
  import EnvVars from './EnvVars.svelte';
  import LogsView from './LogsView.svelte';
  import Deploys from './Deploys.svelte';
  import Backups from './Backups.svelte';
  import { ArrowLeft, Play, Square, RotateCw, Rocket, Hammer, ExternalLink, RefreshCw, Settings2, KeyRound, ScrollText, History, Boxes, Archive, TriangleAlert, Copy, HardDrive, Clock, GitPullRequest, Ellipsis, Pencil, Download, RotateCcw } from 'lucide-svelte';

  let { server, kind, uuid, name, onclose, onchanged, onopen }: { server: string; kind: Kind; uuid: string; name: string; onclose: () => void; onchanged: () => void; onopen: (uuid: string, name: string) => void } = $props();

  type Tab = 'settings' | 'envs' | 'deploys' | 'logs' | 'parts' | 'backups' | 'storages' | 'tasks' | 'previews' | 'manage' | 'danger';
  let obj = $state<Record<string, any> | null>(null);
  let err = $state('');
  let busy = $state(false);
  let tab = $state<Tab>('settings');
  let acting = $state('');
  let confirm = $state<{ action: string; text: string; button: string } | null>(null);
  let focusDeploy = $state('');
  let was = $state<Record<string, any>>({});
  let values = $state<Record<string, any>>({});
  let saving = $state(false);
  let urlsShown = $state(false);
  let part = $state<{ uuid: string; restore: boolean } | null>(null);

  const base = $derived(`${kindPath(kind)}/${uuid}`);
  const title = $derived(obj?.name ?? name);
  const status = $derived(kind === 'service' ? serviceStatus(obj) : obj?.status);
  const st = $derived(stateOf(status));
  const parts = $derived<any[]>(
    kind === 'service' ? [...(obj?.applications ?? []).map((p: any) => ({ ...p, part: 'applications' })), ...(obj?.databases ?? []).map((p: any) => ({ ...p, part: 'databases' }))] : [],
  );

  const urls = $derived(
    kind === 'application'
      ? String(obj?.fqdn ?? '').split(',').map((s) => s.trim()).filter((s) => /^https?:\/\//.test(s))
      : kind === 'service'
        ? parts.map((p) => String(p.fqdn ?? '').split(',')[0].trim()).filter((s) => /^https?:\/\//.test(s))
        : [],
  );
  function serviceStatus(o: Record<string, any> | null): string {
    if (!o) return '';
    if (o.status) return o.status;
    const all = [...(o.applications ?? []), ...(o.databases ?? [])].map((p: any) => stateOf(p.status).state);
    if (all.length === 0) return '';
    if (all.every((s) => s === 'running')) return 'running';
    if (all.every((s) => s === 'stopped')) return 'exited';
    return 'degraded';
  }

  const tabs = $derived(
    (
      [
        ['settings', 'Настройки', Settings2, true],
        ['envs', 'Переменные окружения', KeyRound, true],
        ['parts', 'Части сервиса', Boxes, kind === 'service'],
        ['deploys', 'Деплои', History, kind === 'application'],
        ['backups', 'Резервные копии', Archive, kind === 'database'],
        ['logs', 'Логи', ScrollText, true],
        ['storages', 'Диски и файлы', HardDrive, true],
        ['tasks', 'Задачи', Clock, kind !== 'database'],
        ['previews', 'Предпросмотры', GitPullRequest, kind === 'application' && !!(obj?.git_repository) && obj?.build_pack !== 'dockerimage'],
        ['manage', 'Ещё', Ellipsis, true],
        ['danger', 'Удаление', TriangleAlert, true],
      ] as [Tab, string, any, boolean][]
    ).filter((t) => t[3]),
  );

  const groups = $derived(obj ? resourceGroups(kind, obj) : []);
  const diff = $derived(changes(groups, was, values));
  const dirty = $derived(Object.keys(diff).length > 0);

  async function load(keepForm = false) {
    busy = true;
    try {
      const o = await cf<Record<string, any>>(server, 'GET', base);
      obj = o;
      err = '';
      if (!keepForm) {
        const init = initial(resourceGroups(kind, o), (k) => readField(o, k));
        was = init;
        values = { ...init };
      }
    } catch (e) {
      if (!keepForm || !obj) err = errText(e); // a failed quiet refresh leaves the form alone
    } finally {
      busy = false;
    }
  }
  $effect(() => {
    void base;
    void load();
    return () => {
      following++;
      pending = '';
    };
  });

  // Coolify only queues the work: stopping alone may take half a minute. Look
  // again until the state is the one asked for.
  let following = 0;
  let pending = $state('');
  const goal: Record<string, [string, string]> = { stop: ['stopped', 'останавливается…'], start: ['running', 'запускается…'], deploy: ['running', ''], rebuild: ['running', ''] };
  async function follow(action: string) {
    const me = ++following;
    const [want, label] = goal[action] ?? ['', ''];
    pending = label;
    const building = action === 'deploy' || action === 'rebuild';
    const until = Date.now() + (building ? 600000 : want ? 120000 : 20000);
    while (me === following && Date.now() < until) {
      await new Promise((ok) => setTimeout(ok, building ? 10000 : 3000));
      if (me !== following) return;
      await load(true);
      if (want && st.state === want) break;
    }
    if (me !== following) return;
    pending = '';
    onchanged();
  }

  async function save() {
    saving = true;
    try {
      await cf(server, 'PATCH', base, encodeFields(diff));
      toast('ok', `Настройки «${title}» сохранены. ${kind === 'application' ? 'Они подействуют после деплоя.' : 'Они подействуют после перезапуска.'}`, 7000);
      await load();
      onchanged();
    } catch (e) {
      toast('error', errText(e), 12000);
    } finally {
      saving = false;
    }
  }

  const done: Record<string, string> = { start: 'Coolify запускает', stop: 'Coolify останавливает', restart: 'Coolify перезапускает', deploy: 'Деплой поставлен в очередь:', rebuild: 'Пересборка поставлена в очередь:', latest: 'Coolify скачивает образы и перезапускает' };
  async function run(action: string) {
    confirm = null;
    acting = action;
    try {
      const dep = action === 'latest' ? (await cf(server, 'POST', `${base}/restart?latest=true`), '') : await api.CoolifyAction(server, kind, uuid, action);
      toast('ok', `${done[action]} «${title}».`);
      if (dep) {
        focusDeploy = dep;
        tab = 'deploys';
      }
      void follow(action);
      onchanged();
    } catch (e) {
      toast('error', errText(e), 9000);
    } finally {
      acting = '';
    }
  }
  async function partAct(p: any, action: string) {
    acting = `${action}:${p.uuid}`;
    try {
      await cf(server, 'POST', `${base}/${p.part}/${p.uuid}/${action}`);
      toast('ok', `${done[action]} «${p.human_name || p.name}».`);
      void follow('part');
    } catch (e) {
      toast('error', errText(e), 9000);
    } finally {
      acting = '';
    }
  }

  const logSources = $derived(
    kind === 'service'
      ? parts.map((p) => ({ label: p.human_name || p.name, path: `${base}/${p.part}/${p.uuid}/logs` }))
      : [{ label: title, path: `${base}/logs` }],
  );

  // Deleting: what to take along, and the name typed as a confirmation.
  let del = $state({ volumes: true, configs: true, cleanup: true, networks: true, backups: false, typed: '' });
  let deleting = $state(false);
  async function remove() {
    deleting = true;
    try {
      await cf(server, 'DELETE', base + query({ delete_volumes: del.volumes, delete_configurations: del.configs, docker_cleanup: del.cleanup, delete_connected_networks: del.networks, ...(kind === 'database' ? { delete_backups: del.backups } : {}) }));
      toast('ok', `«${title}» удаляется. Coolify убирает контейнеры в фоне.`, 7000);
      onchanged();
      onclose();
    } catch (e) {
      toast('error', errText(e), 12000);
    } finally {
      deleting = false;
    }
  }

  async function copy(text: string) {
    try {
      await navigator.clipboard.writeText(text);
      toast('ok', 'Скопировано.');
    } catch {
      toast('error', 'Не удалось скопировать.');
    }
  }
</script>

<div class="top fade-in">
  <button class="btn sm ghost" onclick={onclose}><ArrowLeft size={14} /> к списку</button>
  <h2>{title}</h2>
  {#if obj}{#if pending}<span class="pill sky">{pending}</span>{:else}<span class="pill {stateClass(st.state)}">{stateLabel(status)}</span>{/if}{/if}
  {#each urls.slice(0, 2) as u}
    <button class="link mono small" onclick={() => BrowserOpenURL(u)} title="Открыть в браузере">{u.replace(/^https?:\/\//, '')} <ExternalLink size={11} /></button>
  {/each}
  <span class="grow"></span>
  <div class="cf-acts">
    {#if st.state === 'stopped'}
      <button class="btn sm" onclick={() => run('start')} disabled={!!acting}><Play size={13} /> запустить</button>
    {:else}
      <button class="btn sm ghost" onclick={() => (confirm = { action: 'stop', text: `Остановить «${title}»? Он перестанет отвечать, пока вы не запустите его снова.`, button: 'Остановить' })} disabled={!!acting}><Square size={13} /> остановить</button>
      <button class="btn sm ghost" onclick={() => run('restart')} disabled={!!acting}><RotateCw size={13} class={acting === 'restart' ? 'spin' : ''} /> перезапустить</button>
    {/if}
    {#if kind === 'service'}
      <button class="btn sm ghost" title="Скачать свежие образы и перезапустить" onclick={() => (confirm = { action: 'latest', text: `Скачать свежие версии образов «${title}» и перезапустить? Перед крупным обновлением сделайте копию данных.`, button: 'Обновить' })} disabled={!!acting}><Download size={13} /> обновить образы</button>
    {/if}
    {#if kind === 'application'}
      <button class="btn sm" onclick={() => (confirm = { action: 'deploy', text: `Запустить деплой «${title}»? Coolify соберёт свежую версию и заменит ею работающую.`, button: 'Запустить деплой' })} disabled={!!acting}><Rocket size={13} /> деплой</button>
      <button class="btn sm ghost icon" title="Пересобрать с нуля, без кэша" onclick={() => (confirm = { action: 'rebuild', text: `Пересобрать «${title}» с нуля, без кэша? Это дольше обычного деплоя.`, button: 'Пересобрать' })} disabled={!!acting}><Hammer size={13} /></button>
    {/if}
    <button class="btn sm ghost icon" title="Обновить" onclick={() => load(dirty)} disabled={busy}><RefreshCw size={13} class={busy ? 'spin' : ''} /></button>
  </div>
</div>
{#if confirm}
  <div class="cf-confirm" class:calm={confirm.action !== 'stop'}><span>{confirm.text}</span><button class="btn sm" onclick={() => (confirm = null)}>Отмена</button><button class="btn sm {confirm.action === 'stop' ? 'danger' : 'primary'}" onclick={() => confirm && run(confirm.action)}>{confirm.button}</button></div>
{/if}

<nav class="cf-subnav" use:glide>
  {#each tabs as [id, label, Icon]}
    <button class="cf-sub" class:active={tab === id} onclick={() => (tab = id)}><Icon size={14} /> {label}</button>
  {/each}
</nav>

<div class="card fade-in">
  {#if err}
    <p class="bad selectable" style="white-space:pre-wrap">{err}</p>
    <button class="btn sm" onclick={() => load()}>Повторить</button>
  {:else if !obj}
    <div class="cf-spin"></div>
  {:else if tab === 'settings'}
    {#if kind === 'database' && (obj.internal_db_url || obj.external_db_url)}
      <div class="conn">
        <div class="row" style="justify-content:space-between"><b class="small">Строка подключения</b><button class="btn sm ghost" onclick={() => (urlsShown = !urlsShown)}>{urlsShown ? 'скрыть' : 'показать'}</button></div>
        {#each [['Изнутри сервера', obj.internal_db_url], ['Из интернета', obj.external_db_url]] as [label, u]}
          {#if u}
            <div class="connrow"><span class="muted small">{label}</span><code class="mono selectable">{urlsShown ? u : '••••••••••••••••'}</code><button class="btn sm ghost icon" title="Скопировать" onclick={() => copy(u)}><Copy size={13} /></button></div>
          {/if}
        {/each}
      </div>
    {/if}
    <Fields {groups} bind:values disabled={saving} />
    <div class="savebar">
      <span class="muted small">{dirty ? `Изменено полей: ${Object.keys(diff).length}` : 'Изменений нет.'}</span>
      <button class="btn sm" onclick={() => (values = { ...was })} disabled={!dirty || saving}>Вернуть как было</button>
      <button class="btn sm primary" onclick={save} disabled={!dirty || saving}>{saving ? 'Сохраняю…' : 'Сохранить'}</button>
    </div>
  {:else if tab === 'envs'}
    <EnvVars {server} {base} previews={kind === 'application'} />
  {:else if tab === 'deploys'}
    <Deploys {server} {uuid} focus={focusDeploy} />
  {:else if tab === 'backups'}
    <Backups {server} {uuid} name={title} />
  {:else if tab === 'logs'}
    <LogsView {server} sources={logSources} />
  {:else if tab === 'parts'}
    {#if parts.length === 0}
      <p class="muted">Coolify не сообщил, из каких контейнеров состоит сервис.</p>
    {:else}
      <table class="table compact">
        <thead><tr><th>Часть</th><th>Состояние</th><th>Адрес</th><th></th></tr></thead>
        <tbody>
          {#each parts as p (p.uuid)}
            {@const ps = stateOf(p.status)}
            {@const u = String(p.fqdn ?? '').split(',')[0].trim()}
            <tr>
              <td><b>{p.human_name || p.name}</b><div class="muted small mono">{p.image ?? ''}</div></td>
              <td class="cf-nowrap"><span class="pill {stateClass(ps.state)}">{stateLabel(p.status)}</span></td>
              <td>{#if /^https?:\/\//.test(u)}<button class="link mono small" onclick={() => BrowserOpenURL(u)}>{u.replace(/^https?:\/\//, '')} <ExternalLink size={11} /></button>{:else}<span class="muted">—</span>{/if}</td>
              <td class="cf-actions"><div class="cf-acts">
                <button class="btn sm ghost icon" title="Настройки части" onclick={() => (part = part?.uuid === p.uuid && !part?.restore ? null : { uuid: p.uuid, restore: false })}><Pencil size={13} /></button>
                {#if p.part === 'databases'}<button class="btn sm ghost icon" title="Восстановить из копии" onclick={() => (part = part?.uuid === p.uuid && part?.restore ? null : { uuid: p.uuid, restore: true })}><RotateCcw size={13} /></button>{/if}
                {#if ps.state === 'stopped'}
                  <button class="btn sm ghost icon" title="Запустить" onclick={() => partAct(p, 'start')} disabled={!!acting}><Play size={13} /></button>
                {:else}
                  <button class="btn sm ghost icon" title="Остановить" onclick={() => partAct(p, 'stop')} disabled={!!acting}><Square size={13} /></button>
                  <button class="btn sm ghost icon" title="Перезапустить" onclick={() => partAct(p, 'restart')} disabled={!!acting}><RotateCw size={13} class={acting === `restart:${p.uuid}` ? 'spin' : ''} /></button>
                {/if}
              </div></td>
            </tr>
            {#if part?.uuid === p.uuid}
              <tr><td colspan="4">
                {#if part?.restore}<Restore {server} base={`${base}/databases/${p.uuid}`} name={p.human_name || p.name} onclose={() => (part = null)} />
                {:else}<div class="cf-box" style="padding:12px"><SettingsForm {server} path={`${base}/${p.part}/${p.uuid}`} groups={() => partGroups(p.part)} read={readField} saved="Сохранено. Подействует после перезапуска сервиса." onsaved={() => void load(true)} /></div>{/if}
              </td></tr>
            {/if}
          {/each}
        </tbody>
      </table>
      <p class="cf-note">Здесь можно перезапустить одну часть, не трогая остальные. Логи каждой части — на вкладке «Логи».</p>
    {/if}
  {:else if tab === 'storages'}
    <Storages {server} {base} parts={parts.map((p) => ({ uuid: p.uuid, name: p.human_name || p.name }))} />
  {:else if tab === 'tasks'}
    <Tasks {server} {base} containers={parts.map((p) => p.name)} />
  {:else if tab === 'previews'}
    <Previews {server} {base} compose={obj.build_pack === 'dockercompose'} />
  {:else if tab === 'manage'}
    <Manage {server} {kind} {base} {title} {onopen} {onchanged} />
  {:else if tab === 'danger'}
    <h4 class="bad">Удалить «{title}» из Coolify</h4>
    <p class="muted">Контейнеры будут остановлены и удалены. Вернуть это нельзя.</p>
    <div class="dels">
      <label><input type="checkbox" bind:checked={del.volumes} /> <span>Удалить данные (тома)<small class="muted">Всё, что {kind === 'database' ? 'база' : 'приложение'} хранит на диске: записи, загруженные файлы.</small></span></label>
      <label><input type="checkbox" bind:checked={del.configs} /> <span>Удалить файлы настроек на сервере</span></label>
      <label><input type="checkbox" bind:checked={del.networks} /> <span>Удалить сети Docker, созданные для него</span></label>
      <label><input type="checkbox" bind:checked={del.cleanup} /> <span>Убрать за ним неиспользуемые образы</span></label>
      {#if kind === 'database'}<label><input type="checkbox" bind:checked={del.backups} /> <span>Удалить и резервные копии</span></label>{/if}
    </div>
    <label class="typed"><span>Чтобы подтвердить, введите название: <b class="selectable">{title}</b></span><input type="text" autocomplete="off" spellcheck="false" bind:value={del.typed} /></label>
    <button class="btn danger" onclick={remove} disabled={deleting || del.typed.trim() !== String(title).trim()}>{deleting ? 'Удаляю…' : 'Удалить навсегда'}</button>
  {/if}
</div>

<style>
  .top {
    display: flex;
    align-items: center;
    gap: 10px;
    flex-wrap: wrap;
    margin-bottom: 12px;
  }
  .top h2 {
    margin: 0;
    font-size: 17px;
  }
  .grow {
    flex: 1;
  }
  .small {
    font-size: 12px;
  }
  .link {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    color: var(--accent);
    overflow-wrap: anywhere;
    text-align: left;
  }
  .link:hover {
    text-decoration: underline;
  }
  .savebar {
    /* The page scrolls with 26px of padding under the card: reach down over it
       so that fields do not show through below the bar. */
    position: sticky;
    bottom: -26px;
    z-index: 1;
    display: flex;
    align-items: center;
    gap: 10px;
    margin: 16px 0 -14px;
    padding: 10px 0 26px;
    border-top: 1px solid var(--border);
    background: var(--bg-1);
  }
  .savebar span {
    flex: 1;
  }
  .conn {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 10px 12px;
    margin-bottom: 16px;
    border: 1px solid var(--border);
    border-radius: var(--radius);
    background: var(--bg-0);
  }
  .connrow {
    display: grid;
    grid-template-columns: 130px minmax(0, 1fr) auto;
    align-items: center;
    gap: 8px;
  }
  .connrow code {
    overflow-wrap: anywhere;
    font-size: 12px;
  }
  h4 {
    margin: 0 0 6px;
  }
  .dels {
    display: flex;
    flex-direction: column;
    gap: 8px;
    margin: 12px 0;
  }
  .dels label {
    display: flex;
    align-items: flex-start;
    gap: 8px;
    cursor: pointer;
  }
  .dels small {
    display: block;
    font-size: 11.5px;
  }
  .typed {
    display: flex;
    flex-direction: column;
    gap: 6px;
    max-width: 420px;
    margin-bottom: 12px;
  }
</style>
