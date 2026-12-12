<script lang="ts">
  import { cf, listOf, b64, type Kind } from '../../lib/coolify';
  import { toast, errText } from '../../lib/state.svelte';
  import Fields, { type Group } from './Fields.svelte';
  import { X } from 'lucide-svelte';

  let { server, onclose, oncreated }: { server: string; onclose: () => void; oncreated: (kind: Kind, uuid: string, name: string) => void } = $props();

  type What = 'public' | 'image' | 'dockerfile' | 'database' | 'compose' | 'oneclick';
  const whats: [What, string, string][] = [
    ['public', 'Приложение из открытого git-репозитория', 'Coolify скачает код, соберёт и запустит.'],
    ['image', 'Приложение из готового Docker-образа', 'Например nginx:latest или образ из вашего реестра.'],
    ['dockerfile', 'Приложение из Dockerfile', 'Вставьте текст Dockerfile, Coolify соберёт образ.'],
    ['database', 'База данных', 'PostgreSQL, MySQL, Redis и другие.'],
    ['compose', 'Сервис из файла Docker Compose', 'Несколько контейнеров, описанных одним файлом.'],
    ['oneclick', 'Готовый сервис из каталога Coolify', 'По названию из каталога, например uptime-kuma или n8n.'],
  ];
  const engines: [string, string][] = [['postgresql', 'PostgreSQL'], ['mysql', 'MySQL'], ['mariadb', 'MariaDB'], ['mongodb', 'MongoDB'], ['redis', 'Redis'], ['keydb', 'KeyDB'], ['dragonfly', 'Dragonfly'], ['clickhouse', 'ClickHouse']];

  let what = $state<What>('public');
  let projects = $state<any[] | null>(null);
  let servers = $state<any[]>([]);
  let envs = $state<any[]>([]);
  let where = $state({ project: '', env: 'production', server: '' });
  let err = $state('');
  let saving = $state(false);
  let v = $state<Record<string, any>>({ build_pack: 'nixpacks', git_branch: 'main', ports_exposes: '3000', engine: 'postgresql', instant_deploy: true, is_public: false });

  const common: Group = {
    title: 'Название и запуск',
    fields: [
      { key: 'name', label: 'Название', hint: 'Можно оставить пустым: Coolify придумает сам.' },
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
              { key: 'build_pack', label: 'Способ сборки', type: 'select', options: [['nixpacks', 'Nixpacks (сам определит)'], ['railpack', 'Railpack'], ['static', 'Статический сайт'], ['dockerfile', 'Dockerfile из репозитория'], ['dockercompose', 'Docker Compose из репозитория']] },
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
                { title: 'Доступ из интернета', fields: [{ key: 'is_public', label: 'Открыть базу наружу', type: 'bool', hint: 'Без нужды не включайте.' }, { key: 'public_port', label: 'Внешний порт', type: 'number' }] },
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

  const text = (k: string) => String(v[k] ?? '').trim();
  async function create() {
    saving = true;
    try {
      const body: Record<string, unknown> = { project_uuid: where.project, server_uuid: where.server, environment_name: where.env, instant_deploy: !!v.instant_deploy };
      if (text('name')) body.name = text('name');
      let path = '';
      let kind: Kind = 'application';
      if (what === 'public' || what === 'image' || what === 'dockerfile') {
        body.ports_exposes = text('ports_exposes');
        if (text('domains')) body.domains = text('domains');
      }
      if (what === 'public') {
        path = '/applications/public';
        Object.assign(body, { git_repository: text('git_repository'), git_branch: text('git_branch'), build_pack: v.build_pack });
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
        if (v.is_public) Object.assign(body, { is_public: true, ...(v.public_port ? { public_port: Number(v.public_port) } : {}) });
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
  {:else if projects.length === 0 || servers.length === 0}
    <p class="muted">{projects.length === 0 ? 'Сначала создайте проект на вкладке «Проекты».' : 'В Coolify нет ни одного сервера.'}</p>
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
    </div>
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
