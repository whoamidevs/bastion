<script lang="ts">
  import { api } from '../../lib/events';
  import { cf, kindPath, query, b64, stateOf, stateClass, stateLabel, type Kind } from '../../lib/coolify';
  import { toast, errText } from '../../lib/state.svelte';
  import { BrowserOpenURL } from '../../../wailsjs/runtime/runtime';
  import Fields, { initial, changes, type Group } from './Fields.svelte';
  import EnvVars from './EnvVars.svelte';
  import LogsView from './LogsView.svelte';
  import Deploys from './Deploys.svelte';
  import Backups from './Backups.svelte';
  import { ArrowLeft, Play, Square, RotateCw, Rocket, Hammer, ExternalLink, RefreshCw, Settings2, KeyRound, ScrollText, History, Boxes, Archive, TriangleAlert, Copy } from 'lucide-svelte';

  let { server, kind, uuid, name, onclose, onchanged }: { server: string; kind: Kind; uuid: string; name: string; onclose: () => void; onchanged: () => void } = $props();

  type Tab = 'settings' | 'envs' | 'deploys' | 'logs' | 'parts' | 'backups' | 'danger';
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
        ['danger', 'Удаление', TriangleAlert, true],
      ] as [Tab, string, any, boolean][]
    ).filter((t) => t[3]),
  );

  // Which settings each kind of resource has. Keys are Coolify's own field
  // names; anything the answer does not contain is shown empty.
  function groupsFor(o: Record<string, any>): Group[] {
    if (kind === 'service') {
      return [
        { title: 'Основное', fields: [{ key: 'name', label: 'Название' }, { key: 'description', label: 'Описание' }] },
        {
          title: 'Состав',
          fields: [
            { key: 'docker_compose_raw', label: 'Файл Docker Compose', type: 'area', rows: 18, hint: 'Из этого файла Coolify создаёт контейнеры сервиса. Изменения подействуют после перезапуска.' },
            { key: 'connect_to_docker_network', label: 'Подключить к общей сети Coolify', type: 'bool', hint: 'Тогда другие приложения смогут обращаться к сервису по имени контейнера.' },
          ],
        },
      ];
    }
    const limits: Group = {
      title: 'Лимиты',
      fields: [
        { key: 'limits_memory', label: 'Память', placeholder: '0', hint: 'Например 512m или 2g. 0 — без лимита.' },
        { key: 'limits_memory_swap', label: 'Память вместе с подкачкой', placeholder: '0', hint: '0 — как решит Docker.' },
        { key: 'limits_cpus', label: 'Процессор, ядер', placeholder: '0', hint: 'Например 0.5 или 2. 0 — без лимита.' },
      ],
    };
    if (kind === 'database') {
      const creds: [string, string, boolean][] = [
        ['postgres_user', 'Пользователь PostgreSQL', false], ['postgres_password', 'Пароль PostgreSQL', true], ['postgres_db', 'База PostgreSQL', false],
        ['mysql_user', 'Пользователь MySQL', false], ['mysql_password', 'Пароль MySQL', true], ['mysql_root_password', 'Пароль root MySQL', true], ['mysql_database', 'База MySQL', false],
        ['mariadb_user', 'Пользователь MariaDB', false], ['mariadb_password', 'Пароль MariaDB', true], ['mariadb_root_password', 'Пароль root MariaDB', true], ['mariadb_database', 'База MariaDB', false],
        ['mongo_initdb_root_username', 'Администратор MongoDB', false], ['mongo_initdb_root_password', 'Пароль администратора MongoDB', true],
        ['redis_password', 'Пароль Redis', true], ['keydb_password', 'Пароль KeyDB', true], ['dragonfly_password', 'Пароль Dragonfly', true],
        ['clickhouse_admin_user', 'Администратор ClickHouse', false], ['clickhouse_admin_password', 'Пароль администратора ClickHouse', true],
      ];
      const have = creds.filter(([k]) => k in o);
      return [
        { title: 'Основное', fields: [{ key: 'name', label: 'Название' }, { key: 'description', label: 'Описание' }, { key: 'image', label: 'Образ', hint: 'Например postgres:16-alpine.' }] },
        {
          title: 'Доступ из интернета',
          fields: [
            { key: 'is_public', label: 'Открыть базу наружу', type: 'bool', hint: 'База станет доступна из интернета по порту ниже. Без нужды не включайте.' },
            { key: 'public_port', label: 'Внешний порт', type: 'number', placeholder: '5432' },
          ],
        },
        ...(have.length ? [{ title: 'Учётные данные', fields: have.map(([key, label, secret]) => ({ key, label, type: secret ? ('secret' as const) : ('text' as const) })) }] : []),
        limits,
      ];
    }
    const compose = o.build_pack === 'dockercompose';
    return [
      {
        title: 'Основное',
        fields: [
          { key: 'name', label: 'Название' },
          { key: 'description', label: 'Описание' },
          { key: 'domains', label: 'Адреса сайта', wide: true, placeholder: 'https://example.com', hint: 'Через запятую, вместе с https://. Coolify сам выпустит сертификат.' },
        ],
      },
      {
        title: 'Откуда собирается',
        fields: [
          { key: 'git_repository', label: 'Репозиторий' },
          { key: 'git_branch', label: 'Ветка' },
          { key: 'git_commit_sha', label: 'Коммит', hint: 'HEAD — всегда последний.' },
          { key: 'build_pack', label: 'Способ сборки', type: 'select', options: [['nixpacks', 'Nixpacks (сам определит)'], ['railpack', 'Railpack'], ['static', 'Статический сайт'], ['dockerfile', 'Dockerfile'], ['dockercompose', 'Docker Compose']] },
          { key: 'base_directory', label: 'Папка проекта в репозитории', placeholder: '/' },
          ...(compose ? [{ key: 'docker_compose_location', label: 'Путь к файлу compose', placeholder: '/docker-compose.yaml' }] : [{ key: 'dockerfile_location', label: 'Путь к Dockerfile', placeholder: '/Dockerfile' }, { key: 'publish_directory', label: 'Папка с готовым сайтом' }]),
          { key: 'docker_registry_image_name', label: 'Готовый образ', hint: 'Если приложение запускается из образа, а не из кода.' },
          { key: 'docker_registry_image_tag', label: 'Тег образа' },
        ],
      },
      {
        title: 'Команды',
        fields: [
          { key: 'install_command', label: 'Установка зависимостей' },
          { key: 'build_command', label: 'Сборка' },
          { key: 'start_command', label: 'Запуск' },
          { key: 'pre_deployment_command', label: 'Перед деплоем', hint: 'Например миграции базы.' },
          { key: 'post_deployment_command', label: 'После деплоя' },
        ],
      },
      {
        title: 'Сеть',
        fields: [
          { key: 'ports_exposes', label: 'Порт приложения', placeholder: '3000', hint: 'На каком порту приложение слушает внутри контейнера.' },
          { key: 'ports_mappings', label: 'Порты наружу', placeholder: '8080:3000', hint: 'Порт сервера : порт контейнера. Обычно не нужно: трафик идёт через адрес сайта.' },
          { key: 'is_force_https_enabled', label: 'Всегда переводить на https', type: 'bool' },
        ],
      },
      {
        title: 'Проверка, что приложение живо',
        fields: [
          { key: 'health_check_enabled', label: 'Проверять', type: 'bool', hint: 'Coolify считает деплой удачным, только когда проверка проходит.' },
          { key: 'health_check_path', label: 'Адрес проверки', placeholder: '/' },
          { key: 'health_check_port', label: 'Порт проверки' },
          { key: 'health_check_interval', label: 'Интервал, секунд', type: 'number' },
          { key: 'health_check_timeout', label: 'Ждать ответа, секунд', type: 'number' },
          { key: 'health_check_retries', label: 'Попыток', type: 'number' },
        ],
      },
      limits,
      { title: 'Автоматика', fields: [{ key: 'is_auto_deploy_enabled', label: 'Деплоить при каждом push в ветку', type: 'bool' }] },
    ];
  }
  const groups = $derived(obj ? groupsFor(obj) : []);
  const diff = $derived(changes(groups, was, values));
  const dirty = $derived(Object.keys(diff).length > 0);

  // Coolify returns the site addresses as "fqdn" but takes them back as
  // "domains"; a few switches live in a nested "settings" object.
  function read(o: Record<string, any>, key: string): unknown {
    if (key === 'domains') return o.fqdn ?? o.domains;
    return o[key] ?? o.settings?.[key];
  }

  async function load(keepForm = false) {
    busy = true;
    try {
      const o = await cf<Record<string, any>>(server, 'GET', base);
      obj = o;
      err = '';
      if (!keepForm) {
        const init = initial(groupsFor(o), (k) => read(o, k));
        was = init;
        values = { ...init };
      }
    } catch (e) {
      err = errText(e);
    } finally {
      busy = false;
    }
  }
  $effect(() => {
    void base;
    void load();
  });

  async function save() {
    saving = true;
    try {
      const body = { ...diff };
      if (kind === 'service' && typeof body.docker_compose_raw === 'string') body.docker_compose_raw = b64(body.docker_compose_raw);
      await cf(server, 'PATCH', base, body);
      toast('ok', `Настройки «${title}» сохранены. ${kind === 'application' ? 'Они подействуют после деплоя.' : 'Они подействуют после перезапуска.'}`, 7000);
      await load();
      onchanged();
    } catch (e) {
      toast('error', errText(e), 12000);
    } finally {
      saving = false;
    }
  }

  const done: Record<string, string> = { start: 'Coolify запускает', stop: 'Coolify останавливает', restart: 'Coolify перезапускает', deploy: 'Деплой поставлен в очередь:', rebuild: 'Пересборка поставлена в очередь:' };
  async function run(action: string) {
    confirm = null;
    acting = action;
    try {
      const dep = await api.CoolifyAction(server, kind, uuid, action);
      toast('ok', `${done[action]} «${title}».`);
      if (dep) {
        focusDeploy = dep;
        tab = 'deploys';
      }
      setTimeout(() => void load(true), 2500);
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
      setTimeout(() => void load(true), 2500);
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
  {#if obj}<span class="pill {stateClass(st.state)}">{stateLabel(status)}</span>{/if}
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

<nav class="cf-subnav">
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
    <Backups {server} {uuid} />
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
                {#if ps.state === 'stopped'}
                  <button class="btn sm ghost icon" title="Запустить" onclick={() => partAct(p, 'start')} disabled={!!acting}><Play size={13} /></button>
                {:else}
                  <button class="btn sm ghost icon" title="Остановить" onclick={() => partAct(p, 'stop')} disabled={!!acting}><Square size={13} /></button>
                  <button class="btn sm ghost icon" title="Перезапустить" onclick={() => partAct(p, 'restart')} disabled={!!acting}><RotateCw size={13} class={acting === `restart:${p.uuid}` ? 'spin' : ''} /></button>
                {/if}
              </div></td>
            </tr>
          {/each}
        </tbody>
      </table>
      <p class="cf-note">Здесь можно перезапустить одну часть, не трогая остальные. Логи каждой части — на вкладке «Логи».</p>
    {/if}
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
