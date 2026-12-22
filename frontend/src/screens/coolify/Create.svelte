<script lang="ts">
  import { api } from '../../lib/events';
  import type { desktop } from '../../../wailsjs/go/models';
  import { buildPacks } from '../../lib/coolify-fields';
  import { cf, listOf, b64, type Kind } from '../../lib/coolify';
  import { toast, errText } from '../../lib/state.svelte';
  import Fields, { type Field, type Group } from './Fields.svelte';
  import { untrack } from 'svelte';
  import { X } from 'lucide-svelte';

  let { server, onclose, oncreated }: { server: string; onclose: () => void; oncreated: (kind: Kind, uuid: string, name: string) => void } = $props();

  type What = 'public' | 'github' | 'key' | 'image' | 'dockerfile' | 'database' | 'compose' | 'oneclick';
  const whats: [What, string, string][] = [
    ['public', 'Приложение из открытого git-репозитория', 'Coolify скачает код, соберёт и запустит.'],
    ['github', 'Приложение из репозитория GitHub', 'В том числе закрытого, через подключённый GitHub App.'],
    ['key', 'Приложение из закрытого репозитория по ключу', 'GitLab, Gitea, свой git: доступ по SSH-ключу.'],
    ['image', 'Приложение из готового Docker-образа', 'Например nginx:latest или образ из вашего реестра.'],
    ['dockerfile', 'Приложение из Dockerfile', 'Вставьте текст Dockerfile, Coolify соберёт образ.'],
    ['database', 'База данных', 'PostgreSQL, MySQL, Redis и другие.'],
    ['compose', 'Сервис из файла Docker Compose', 'Несколько контейнеров, описанных одним файлом.'],
    ['oneclick', 'Готовый сервис из каталога Coolify', 'WordPress, n8n, Uptime Kuma и сотни других.'],
  ];
  const engines: [string, string][] = [['postgresql', 'PostgreSQL'], ['mysql', 'MySQL'], ['mariadb', 'MariaDB'], ['mongodb', 'MongoDB'], ['redis', 'Redis'], ['keydb', 'KeyDB'], ['dragonfly', 'Dragonfly'], ['clickhouse', 'ClickHouse'], ['sqlite', 'SQLite']];

  let what = $state<What>('public');
  let projects = $state<any[] | null>(null);
  let servers = $state<any[]>([]);
  let envs = $state<any[]>([]);
  let where = $state({ project: '', env: 'production', server: '', dest: '' });
  let dests = $state<any[]>([]);
  let ghApps = $state<any[]>([]);
  let sshKeys = $state<any[]>([]);
  let repos = $state<any[] | null>(null);
  let branches = $state<string[]>([]);
  let catalog = $state<desktop.CoolifyTemplate[] | null>(null);
  let catalogErr = $state('');
  let find = $state('');
  let err = $state('');
  let saving = $state(false);
  let v = $state<Record<string, any>>({ build_pack: 'nixpacks', git_branch: 'main', ports_exposes: '3000', engine: 'postgresql', instant_deploy: true, is_public: false });

  const common: Group = {
    title: 'Название и запуск',
    fields: [
      { key: 'name', label: 'Название', hint: 'Не короче трёх букв. Можно оставить пустым: Coolify придумает сам.' },
      { key: 'instant_deploy', label: 'Сразу запустить', type: 'bool' },
    ],
  };
  const site: Group = {
    title: 'Сеть',
    fields: [
      { key: 'ports_exposes', label: 'Порт приложения', required: true, placeholder: '3000', hint: 'На каком порту приложение слушает внутри контейнера.' },
      { key: 'domains', label: 'Адрес сайта', placeholder: 'https://example.com', hint: 'Можно оставить пустым: Coolify выдаст временный адрес.' },
    ],
  };
  const groups = $derived<Group[]>(
    what === 'public'
      ? [
          {
            title: 'Код',
            fields: [
              { key: 'git_repository', label: 'Адрес репозитория', required: true, wide: true, placeholder: 'https://github.com/user/repo' },
              { key: 'git_branch', label: 'Ветка', required: true },
              { key: 'build_pack', label: 'Способ сборки', type: 'select', options: buildPacks },
            ],
          },
          site,
          common,
        ]
      : what === 'github'
        ? [
            {
              title: 'Код',
              fields: [
                { key: 'github_app_uuid', label: 'Подключение', type: 'select', required: true, options: ghApps.map((g) => [g.uuid, g.name]), hint: ghApps.length ? undefined : 'GitHub ещё не подключён: это делается в разделе «Ключи и репозитории».' },
                repos?.length ? { key: 'git_repository', label: 'Репозиторий', type: 'select', required: true, options: repos.map((r) => [r.full_name, r.full_name]) } : { key: 'git_repository', label: 'Репозиторий', required: true, placeholder: 'user/repo' },
                branches.length ? { key: 'git_branch', label: 'Ветка', type: 'select', required: true, options: branches.map((b) => [b, b]) } : { key: 'git_branch', label: 'Ветка', required: true },
                { key: 'build_pack', label: 'Способ сборки', type: 'select', options: buildPacks },
              ],
            },
            site,
            common,
          ]
      : what === 'key'
        ? [
            {
              title: 'Код',
              fields: [
                { key: 'git_repository', label: 'Адрес репозитория', required: true, wide: true, placeholder: 'git@gitlab.com:user/repo.git' },
                { key: 'private_key_uuid', label: 'Ключ', type: 'select', required: true, options: sshKeys.map((k) => [k.uuid, k.name]), hint: 'Его открытая часть должна быть в репозитории среди ключей для деплоя.' },
                { key: 'git_branch', label: 'Ветка', required: true },
                { key: 'build_pack', label: 'Способ сборки', type: 'select', options: buildPacks },
              ],
            },
            site,
            common,
          ]
      : what === 'image'
        ? [{ title: 'Образ', fields: [{ key: 'docker_registry_image_name', label: 'Образ', required: true, placeholder: 'nginx' }, { key: 'docker_registry_image_tag', label: 'Тег', placeholder: 'latest' }] }, site, common]
        : what === 'dockerfile'
          ? [{ title: 'Dockerfile', fields: [{ key: 'dockerfile', label: 'Текст Dockerfile', type: 'area', rows: 12, required: true, placeholder: 'FROM nginx:alpine\nCOPY . /usr/share/nginx/html' }] }, site, common]
          : what === 'database'
            ? [
                { title: 'База', fields: [{ key: 'engine', label: 'Какая', type: 'select', options: engines }, { key: 'image', label: 'Образ', hint: 'Пусто — версия по умолчанию.' }] },
                ...(v.engine === 'sqlite' ? [] : [{ title: 'Доступ из интернета', fields: [{ key: 'is_public', label: 'Открыть базу наружу', type: 'bool', hint: 'Без нужды не включайте.' }, { key: 'public_port', label: 'Внешний порт', type: 'number' }] as Field[] }]),
                common,
              ]
            : what === 'compose'
              ? [{ title: 'Состав', fields: [{ key: 'docker_compose_raw', label: 'Файл Docker Compose', type: 'area', rows: 14, required: true, placeholder: 'services:\n  web:\n    image: nginx:alpine' }] }, common]
              : [{ title: 'Сервис', fields: [{ key: 'type', label: 'Название в каталоге Coolify', required: true, placeholder: 'uptime-kuma', hint: 'Как в адресе на странице сервиса в документации Coolify: строчными буквами, через дефис.' }] }, common],
  );
  const missing = $derived(groups.flatMap((g) => g.fields).filter((f) => f.required && !String(v[f.key] ?? '').trim()).map((f) => f.label));

  async function load() {
    try {
      const [p, s] = await Promise.all([cf(server, 'GET', '/projects'), cf(server, 'GET', '/servers')]);
      projects = listOf(p);
      servers = listOf(s);
      where.project = projects[0]?.uuid ?? '';
      where.server = servers[0]?.uuid ?? '';
    } catch (e) {
      err = errText(e);
    }
  }
  $effect(() => {
    void server;
    void load();
  });
  // A fresh Coolify has no project, and nothing can be created without one.
  let first = $state('Мой проект');
  async function addProject() {
    saving = true;
    try {
      await cf(server, 'POST', '/projects', { name: first.trim() });
      await load();
    } catch (e) {
      toast('error', errText(e), 9000);
    } finally {
      saving = false;
    }
  }
  $effect(() => {
    const p = where.project;
    if (!p) return;
    cf(server, 'GET', `/projects/${p}/environments`)
      .then((r) => {
        if (where.project !== p) return;
        envs = listOf(r, 'environments');
        if (!envs.some((e) => e.name === where.env)) where.env = envs[0]?.name ?? 'production';
      })
      .catch(() => (envs = []));
  });

  // Networks of the chosen server: with several of them Coolify wants to know which.
  $effect(() => {
    const s = where.server;
    where.dest = '';
    dests = [];
    if (!s) return;
    cf(server, 'GET', `/servers/${s}/destinations`)
      .then((r) => {
        if (where.server !== s) return;
        dests = listOf(r);
        where.dest = dests[0]?.uuid ?? '';
      })
      .catch(() => {});
  });
  $effect(() => {
    if (what === 'github')
      cf(server, 'GET', '/github-apps')
        .then((r) => {
          ghApps = listOf(r).filter((g) => !g.is_public);
          v.github_app_uuid ??= ghApps[0]?.uuid;
        })
        .catch((e) => toast('error', errText(e), 9000));
    if (what === 'key')
      cf(server, 'GET', '/security/keys')
        .then((r) => {
          sshKeys = listOf(r);
          v.private_key_uuid ??= sshKeys[0]?.uuid;
        })
        .catch((e) => toast('error', errText(e), 9000));
    if (what === 'oneclick' && untrack(() => !catalog && !catalogErr)) api.CoolifyCatalog(server).then((r) => (catalog = r ?? [])).catch((e) => (catalogErr = errText(e)));
  });
  $effect(() => {
    const app = ghApps.find((g) => g.uuid === v.github_app_uuid);
    repos = null;
    if (what !== 'github' || !app) return;
    cf(server, 'GET', `/github-apps/${app.id}/repositories`)
      .then((r) => {
        repos = listOf(r, 'repositories');
        if (repos.length && !repos.some((x) => x.full_name === v.git_repository)) v.git_repository = repos[0].full_name;
      })
      .catch((e) => toast('error', errText(e), 9000));
  });
  $effect(() => {
    const app = ghApps.find((g) => g.uuid === v.github_app_uuid);
    const repo = String(v.git_repository ?? '');
    branches = [];
    if (what !== 'github' || !app || !repos?.some((r) => r.full_name === repo)) return;
    cf(server, 'GET', `/github-apps/${app.id}/repositories/${repo}/branches`)
      .then((r) => {
        if (v.git_repository !== repo) return;
        branches = listOf(r, 'branches').map((b) => b.name);
        const main = repos?.find((x) => x.full_name === repo)?.default_branch;
        if (branches.length && !branches.includes(v.git_branch)) v.git_branch = branches.includes(main) ? main : branches[0];
      })
      .catch(() => {});
  });
  const found = $derived((catalog ?? []).filter((t) => !find.trim() || `${t.key} ${t.slogan ?? ''} ${t.category ?? ''}`.toLowerCase().includes(find.trim().toLowerCase())));

  const text = (k: string) => String(v[k] ?? '').trim();
  async function create() {
    saving = true;
    try {
      const body: Record<string, unknown> = { project_uuid: where.project, server_uuid: where.server, environment_name: where.env, instant_deploy: !!v.instant_deploy };
      if (text('name')) body.name = text('name');
      let path = '';
      let kind: Kind = 'application';
      if (dests.length > 1 && where.dest) body.destination_uuid = where.dest;
      if (what !== 'database' && what !== 'compose' && what !== 'oneclick') {
        body.ports_exposes = text('ports_exposes');
        if (text('domains')) body.domains = text('domains');
      }
      if (what === 'public') {
        path = '/applications/public';
        Object.assign(body, { git_repository: text('git_repository'), git_branch: text('git_branch'), build_pack: v.build_pack });
      } else if (what === 'github') {
        path = '/applications/private-github-app';
        Object.assign(body, { github_app_uuid: v.github_app_uuid, git_repository: text('git_repository'), git_branch: text('git_branch'), build_pack: v.build_pack });
      } else if (what === 'key') {
        path = '/applications/private-deploy-key';
        Object.assign(body, { private_key_uuid: v.private_key_uuid, git_repository: text('git_repository'), git_branch: text('git_branch'), build_pack: v.build_pack });
      } else if (what === 'image') {
        path = '/applications/dockerimage';
        body.docker_registry_image_name = text('docker_registry_image_name');
        if (text('docker_registry_image_tag')) body.docker_registry_image_tag = text('docker_registry_image_tag');
      } else if (what === 'dockerfile') {
        path = '/applications/dockerfile';
        body.dockerfile = b64(String(v.dockerfile));
      } else if (what === 'database') {
        path = `/databases/${v.engine}`;
        kind = 'database';
        if (text('image')) body.image = text('image');
        if (v.is_public && v.engine !== 'sqlite') Object.assign(body, { is_public: true, ...(v.public_port ? { public_port: Number(v.public_port) } : {}) });
      } else {
        path = '/services';
        kind = 'service';
        if (what === 'compose') body.docker_compose_raw = b64(String(v.docker_compose_raw));
        else body.type = text('type');
      }
      const r = await cf<any>(server, 'POST', path, body);
      toast('ok', v.instant_deploy ? 'Создано. Coolify уже запускает.' : 'Создано.', 7000);
      oncreated(kind, String(r?.uuid ?? ''), text('name') || text('type') || text('docker_registry_image_name') || 'новый ресурс');
    } catch (e) {
      toast('error', errText(e), 14000);
    } finally {
      saving = false;
    }
  }
</script>

<div class="card fade-in">
  <div class="cf-bar"><h3 style="margin:0">Создать в Coolify</h3><span class="grow"></span><button class="btn sm ghost icon" title="Закрыть" onclick={onclose}><X size={14} /></button></div>
  {#if err}
    <p class="bad small selectable" style="white-space:pre-wrap">{err}</p>
  {:else if !projects}
    <div class="cf-spin"></div>
  {:else if servers.length === 0}
    <p class="muted">В Coolify нет ни одного сервера. Добавьте его в разделе «Серверы».</p>
  {:else if projects.length === 0}
    <p class="muted">Приложения, базы и сервисы лежат в проектах, а в Coolify пока нет ни одного. Назовите первый.</p>
    <div class="row" style="gap:8px"><input type="text" placeholder="Название проекта" bind:value={first} onkeydown={(e) => e.key === 'Enter' && first.trim() && addProject()} /><button class="btn primary" onclick={addProject} disabled={saving || !first.trim()}>Создать проект</button></div>
  {:else}
    <div class="whats">
      {#each whats as [id, label, hint]}
        <label class="what" class:on={what === id}><input type="radio" name="cf-what" value={id} bind:group={what} /><span><b>{label}</b><small class="muted">{hint}</small></span></label>
      {/each}
    </div>
    <h4>Куда</h4>
    <div class="where">
      <label><span>Проект</span><select bind:value={where.project}>{#each projects as p}<option value={p.uuid}>{p.name}</option>{/each}</select></label>
      <label><span>Окружение</span><select bind:value={where.env}>{#each envs as e}<option value={e.name}>{e.name}</option>{/each}{#if envs.length === 0}<option value={where.env}>{where.env}</option>{/if}</select></label>
      <label><span>Сервер</span><select bind:value={where.server}>{#each servers as s}<option value={s.uuid}>{s.name}</option>{/each}</select></label>
      {#if dests.length > 1}<label><span>Сеть</span><select bind:value={where.dest}>{#each dests as d}<option value={d.uuid}>{d.name}</option>{/each}</select></label>{/if}
    </div>
    {#if what === 'oneclick'}
      <h4>Каталог</h4>
      {#if catalogErr}<p class="muted">Каталог прочитать не удалось. Впишите название сервиса ниже.</p>
      {:else if !catalog}<div class="cf-spin"></div>
      {:else}
        <input class="find" type="text" placeholder="найти: wordpress, mail, monitoring…" bind:value={find} />
        <div class="catalog">
          {#each found.slice(0, 60) as t (t.key)}<button class="tpl" class:on={v.type === t.key} onclick={() => (v.type = t.key)}><b>{t.key}</b><small class="muted">{t.slogan}</small></button>{:else}<p class="muted">Ничего не нашлось.</p>{/each}
        </div>
        {#if found.length > 60}<p class="muted small">Показаны первые 60 из {found.length}. Уточните поиск.</p>{/if}
      {/if}
    {/if}
    <div style="margin-top:16px"><Fields {groups} bind:values={v} disabled={saving} /></div>
    <div class="cf-bar" style="margin:16px 0 0">
      <span class="muted small grow">{missing.length ? `Заполните: ${missing.join(', ')}.` : 'Остальное — домены, переменные, лимиты — настраивается после создания.'}</span>
      <button class="btn sm" onclick={onclose} disabled={saving}>Отмена</button>
      <button class="btn sm primary" onclick={create} disabled={saving || missing.length > 0 || !where.project || !where.server}>{saving ? 'Создаю…' : 'Создать'}</button>
    </div>
  {/if}
</div>

<style>
  .small {
    font-size: 12px;
  }
  h4 {
    margin: 18px 0 8px;
    font-size: 11.5px;
    font-weight: 600;
    color: var(--text-3);
    text-transform: uppercase;
    letter-spacing: 0.06em;
  }
  .whats {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(260px, 1fr));
    gap: 8px;
  }
  .what {
    display: flex;
    align-items: flex-start;
    gap: 8px;
    padding: 10px 12px;
    border: 1px solid var(--border);
    border-radius: var(--radius);
    cursor: pointer;
  }
  .what.on {
    border-color: var(--accent);
    background: var(--accent-bg);
  }
  .what input {
    margin-top: 3px;
  }
  .what small {
    display: block;
    font-size: 11.5px;
    line-height: 1.4;
  }
  .find {
    width: 320px;
    max-width: 100%;
    margin-bottom: 8px;
  }
  .catalog {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
    gap: 6px;
    max-height: 300px;
    overflow-y: auto;
  }
  .tpl {
    text-align: left;
    padding: 8px 10px;
    border: 1px solid var(--border);
    border-radius: var(--radius);
  }
  .tpl:hover,
  .tpl.on {
    border-color: var(--accent);
  }
  .tpl.on {
    background: var(--accent-bg);
  }
  .tpl small {
    display: block;
    font-size: 11.5px;
    line-height: 1.35;
  }
  .where {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(200px, 1fr));
    gap: 10px 14px;
  }
  .where label {
    display: flex;
    flex-direction: column;
    gap: 4px;
    font-size: 12.5px;
    font-weight: 500;
  }
  .where select {
    font-size: 12.5px;
  }
</style>
