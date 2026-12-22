// Which settings each thing in Coolify has. Keys are Coolify's own field
// names; the hidden traps of its API (text that must travel as base64,
// addresses read under one name and written under another) are dealt with in
// readField and encodeFields, so the screens see plain values.
import type { Field, Group } from '../screens/coolify/Fields.svelte';
import { b64, unb64, type Kind } from './coolify';

type Obj = Record<string, any>;

const redirects: [string, string][] = [['both', 'с www и без — оба работают'], ['www', 'переводить на www'], ['non-www', 'переводить на адрес без www']];
export const buildPacks: [string, string][] = [['nixpacks', 'Nixpacks (сам определит)'], ['railpack', 'Railpack'], ['static', 'Статический сайт'], ['dockerfile', 'Dockerfile из репозитория'], ['dockercompose', 'Docker Compose из репозитория']];

const limits: Group = {
  title: 'Лимиты',
  fields: [
    { key: 'limits_memory', label: 'Память', placeholder: '0', hint: 'Например 512m или 2g. 0 — без лимита.' },
    { key: 'limits_memory_swap', label: 'Память вместе с подкачкой', placeholder: '0', hint: '0 — как решит Docker.' },
    { key: 'limits_cpus', label: 'Процессор, ядер', placeholder: '0', hint: 'Например 0.5 или 2. 0 — без лимита.' },
    { key: 'limits_memory_reservation', label: 'Гарантированная память', placeholder: '0', hint: 'Сколько памяти придержать, когда её не хватает всем.' },
    { key: 'limits_cpuset', label: 'Номера ядер', placeholder: '0-2', hint: 'Пусто — любые.' },
    { key: 'limits_cpu_shares', label: 'Вес процессора', type: 'number', placeholder: '1024', hint: 'Кому достанется больше, когда процессор занят.' },
  ],
};

function applicationGroups(o: Obj): Group[] {
  const compose = o.build_pack === 'dockercompose';
  const image = o.build_pack === 'dockerimage';
  const inline = !!o.dockerfile;
  return [
    {
      title: 'Основное',
      fields: [
        { key: 'name', label: 'Название' },
        { key: 'description', label: 'Описание' },
        compose
          ? { key: 'compose_domains', label: 'Адреса частей', type: 'area', rows: 3, placeholder: 'web=https://example.com', hint: 'По строке на каждую часть из файла compose: имя=адрес вместе с https://.' }
          : { key: 'domains', label: 'Адреса сайта', wide: true, placeholder: 'https://example.com', hint: 'Через запятую, вместе с https://. Coolify сам выпустит сертификат.' },
        { key: 'redirect', label: 'Адрес с www', type: 'select', options: redirects },
      ],
    },
    {
      title: 'Откуда собирается',
      fields: [
        ...(image
          ? []
          : ([
              ...(inline
                ? [{ key: 'dockerfile', label: 'Текст Dockerfile', type: 'area', rows: 12 }]
                : [
                    { key: 'git_repository', label: 'Репозиторий' },
                    { key: 'git_branch', label: 'Ветка' },
                    { key: 'git_commit_sha', label: 'Коммит', hint: 'HEAD — всегда последний.' },
                    { key: 'build_pack', label: 'Способ сборки', type: 'select', options: buildPacks },
                    { key: 'base_directory', label: 'Папка проекта в репозитории', placeholder: '/' },
                    ...(compose
                      ? [{ key: 'docker_compose_location', label: 'Путь к файлу compose', placeholder: '/docker-compose.yaml' }]
                      : [{ key: 'dockerfile_location', label: 'Путь к Dockerfile', placeholder: '/Dockerfile' }, { key: 'publish_directory', label: 'Папка с готовым сайтом' }]),
                    { key: 'watch_paths', label: 'Деплоить, только если изменились', type: 'area', rows: 2, placeholder: 'src/**', hint: 'По пути на строку. Пусто — при любом изменении.' },
                  ]),
              { key: 'dockerfile_target_build', label: 'Этап сборки Dockerfile', hint: 'Если в нём несколько этапов.' },
            ] as Field[])),
        { key: 'docker_registry_image_name', label: 'Готовый образ', hint: image ? undefined : 'Куда отправлять собранный образ. Обычно пусто.' },
        { key: 'docker_registry_image_tag', label: 'Тег образа' },
      ],
    },
    {
      title: 'Команды',
      fields: [
        ...(compose
          ? [
              { key: 'docker_compose_custom_build_command', label: 'Своя команда сборки compose' },
              { key: 'docker_compose_custom_start_command', label: 'Своя команда запуска compose' },
            ]
          : [
              { key: 'install_command', label: 'Установка зависимостей' },
              { key: 'build_command', label: 'Сборка' },
              { key: 'start_command', label: 'Запуск' },
            ]),
        { key: 'pre_deployment_command', label: 'Перед деплоем', hint: 'Например миграции базы.' },
        { key: 'post_deployment_command', label: 'После деплоя' },
      ],
    },
    {
      title: 'Сеть',
      fields: [
        ...(compose
          ? []
          : [
              { key: 'ports_exposes', label: 'Порт приложения', placeholder: '3000', hint: 'На каком порту приложение слушает внутри контейнера.' },
              { key: 'ports_mappings', label: 'Порты наружу', placeholder: '8080:3000', hint: 'Порт сервера : порт контейнера. Обычно не нужно: трафик идёт через адрес сайта.' },
            ]),
        { key: 'is_force_https_enabled', label: 'Всегда переводить на https', type: 'bool' },
        { key: 'is_gzip_enabled', label: 'Сжимать ответы', type: 'bool' },
        { key: 'is_stripprefix_enabled', label: 'Убирать путь из адреса', type: 'bool', hint: 'Для адресов вида example.com/app: приложение получит запрос без /app.' },
        { key: 'connect_to_docker_network', label: 'Подключить к общей сети Coolify', type: 'bool', hint: 'Тогда приложение видит базы и сервисы по имени контейнера.' },
      ],
    },
    {
      title: 'Вход по паролю',
      fold: !o.is_http_basic_auth_enabled,
      fields: [
        { key: 'is_http_basic_auth_enabled', label: 'Спрашивать пароль на сайте', type: 'bool' },
        { key: 'http_basic_auth_username', label: 'Имя' },
        { key: 'http_basic_auth_password', label: 'Пароль', type: 'secret' },
      ],
    },
    {
      title: 'Проверка, что приложение живо',
      fields: [
        { key: 'health_check_enabled', label: 'Проверять', type: 'bool', hint: 'Coolify считает деплой удачным, только когда проверка проходит.' },
        { key: 'health_check_path', label: 'Адрес проверки', placeholder: '/' },
        { key: 'health_check_port', label: 'Порт проверки' },
        { key: 'health_check_return_code', label: 'Ожидаемый код ответа', type: 'number', placeholder: '200' },
        { key: 'health_check_interval', label: 'Интервал, секунд', type: 'number' },
        { key: 'health_check_timeout', label: 'Ждать ответа, секунд', type: 'number' },
        { key: 'health_check_retries', label: 'Попыток', type: 'number' },
        { key: 'health_check_start_period', label: 'Дать на запуск, секунд', type: 'number' },
      ],
    },
    limits,
    {
      title: 'Автоматика',
      fields: [
        { key: 'is_auto_deploy_enabled', label: 'Деплоить при каждом push в ветку', type: 'bool' },
        { key: 'is_preview_deployments_enabled', label: 'Предпросмотр для pull request', type: 'bool', hint: 'Coolify запускает отдельную копию для каждого запроса на изменения.' },
        { key: 'is_auto_cancel_queued_deployments_enabled', label: 'Отменять деплои, ждущие в очереди, когда пришёл новый', type: 'bool' },
        { key: 'docker_images_to_keep', label: 'Сколько прежних версий хранить', type: 'number', hint: 'К ним можно вернуться на вкладке «Деплои».' },
      ],
    },
    {
      title: 'Сборка: тонкие настройки',
      fold: true,
      fields: [
        { key: 'use_build_server', label: 'Собирать на отдельном сервере', type: 'bool' },
        { key: 'disable_build_cache', label: 'Всегда собирать без кэша', type: 'bool' },
        { key: 'use_build_secrets', label: 'Передавать переменные в сборку как секреты', type: 'bool' },
        { key: 'inject_build_args_to_dockerfile', label: 'Добавлять переменные в Dockerfile', type: 'bool' },
        { key: 'include_source_commit_in_build', label: 'Передавать в сборку номер коммита', type: 'bool' },
        { key: 'is_git_submodules_enabled', label: 'Скачивать подмодули git', type: 'bool' },
        { key: 'is_git_lfs_enabled', label: 'Скачивать большие файлы git (LFS)', type: 'bool' },
        { key: 'is_git_shallow_clone_enabled', label: 'Скачивать только последний коммит', type: 'bool' },
      ],
    },
    {
      title: 'Контейнер: тонкие настройки',
      fold: true,
      fields: [
        { key: 'custom_docker_run_options', label: 'Дополнительные параметры docker run', wide: true, placeholder: '--cap-add=NET_ADMIN' },
        { key: 'is_consistent_container_name_enabled', label: 'Постоянное имя контейнера', type: 'bool', hint: 'Тогда при деплое сайт ненадолго прерывается.' },
        { key: 'custom_internal_name', label: 'Своё имя контейнера' },
        { key: 'stop_grace_period', label: 'Ждать при остановке, секунд', type: 'number' },
        { key: 'max_restart_count', label: 'Сколько раз перезапускать после сбоя', type: 'number' },
        { key: 'is_log_drain_enabled', label: 'Отправлять логи во внешнюю систему', type: 'bool', hint: 'Настраивается у сервера, на вкладке «Отправка логов».' },
        { key: 'is_container_label_readonly_enabled', label: 'Метки контейнера составляет Coolify', type: 'bool', hint: 'Снимите, чтобы изменить метки ниже.' },
        { key: 'custom_labels', label: 'Метки контейнера', type: 'area', rows: 8 },
      ],
    },
    {
      title: 'Секреты для вебхуков',
      fold: true,
      fields: [
        { key: 'manual_webhook_secret_github', label: 'GitHub', type: 'secret' },
        { key: 'manual_webhook_secret_gitlab', label: 'GitLab', type: 'secret' },
        { key: 'manual_webhook_secret_bitbucket', label: 'Bitbucket', type: 'secret' },
        { key: 'manual_webhook_secret_gitea', label: 'Gitea', type: 'secret' },
      ],
    },
  ];
}

const dbCreds: [string, string, boolean][] = [
  ['postgres_user', 'Пользователь PostgreSQL', false], ['postgres_password', 'Пароль PostgreSQL', true], ['postgres_db', 'База PostgreSQL', false],
  ['mysql_user', 'Пользователь MySQL', false], ['mysql_password', 'Пароль MySQL', true], ['mysql_root_password', 'Пароль root MySQL', true], ['mysql_database', 'База MySQL', false],
  ['mariadb_user', 'Пользователь MariaDB', false], ['mariadb_password', 'Пароль MariaDB', true], ['mariadb_root_password', 'Пароль root MariaDB', true], ['mariadb_database', 'База MariaDB', false],
  ['mongo_initdb_root_username', 'Администратор MongoDB', false], ['mongo_initdb_root_password', 'Пароль администратора MongoDB', true], ['mongo_initdb_database', 'База MongoDB', false],
  ['redis_password', 'Пароль Redis', true], ['keydb_password', 'Пароль KeyDB', true], ['dragonfly_password', 'Пароль Dragonfly', true],
  ['clickhouse_admin_user', 'Администратор ClickHouse', false], ['clickhouse_admin_password', 'Пароль администратора ClickHouse', true],
];
const dbConfs = ['postgres_conf', 'mysql_conf', 'mariadb_conf', 'mongo_conf', 'redis_conf', 'keydb_conf'];

function databaseGroups(o: Obj): Group[] {
  const creds = dbCreds.filter(([k]) => k in o);
  const conf = dbConfs.filter((k) => k in o);
  return [
    { title: 'Основное', fields: [{ key: 'name', label: 'Название' }, { key: 'description', label: 'Описание' }, { key: 'image', label: 'Образ', hint: 'Например postgres:16-alpine.' }] },
    {
      title: 'Доступ из интернета',
      fields: [
        { key: 'is_public', label: 'Открыть базу наружу', type: 'bool', hint: 'База станет доступна из интернета по порту ниже. Без нужды не включайте.' },
        { key: 'public_port', label: 'Внешний порт', type: 'number', placeholder: '5432' },
        { key: 'public_port_timeout', label: 'Закрывать соединение без дела, секунд', type: 'number' },
      ],
    },
    ...(creds.length ? [{ title: 'Учётные данные', fields: creds.map(([key, label, secret]) => ({ key, label, type: secret ? ('secret' as const) : ('text' as const) })) }] : []),
    ...(conf.length ? [{ title: 'Файл настроек базы', fold: true, fields: conf.map((key) => ({ key, label: 'Свои настройки', type: 'area' as const, rows: 10, hint: 'Подействуют после перезапуска базы.' })) }] : []),
    limits,
  ];
}

function serviceGroups(): Group[] {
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

export function resourceGroups(kind: Kind, o: Obj): Group[] {
  return kind === 'application' ? applicationGroups(o) : kind === 'database' ? databaseGroups(o) : serviceGroups();
}

/** Compose addresses: Coolify keeps {"web":{"domain":"https://…"}} as text. */
function composeDomains(raw: unknown): string {
  let v: any = raw;
  if (typeof v === 'string') {
    try {
      v = JSON.parse(v);
    } catch {
      return '';
    }
  }
  if (!v || typeof v !== 'object') return '';
  const rows = Array.isArray(v) ? v.map((x) => [x?.name, x?.domain]) : Object.entries(v).map(([k, x]) => [k, (x as any)?.domain ?? x]);
  return rows.filter(([k, d]) => k && typeof d === 'string' && d).map(([k, d]) => `${k}=${d}`).join('\n');
}

/**
 * What a field holds now. Coolify returns the site addresses as "fqdn" but
 * takes them back as "domains"; switches live in a nested "settings" object.
 */
export function readField(o: Obj, key: string): unknown {
  if (key === 'domains' || key === 'url') return o.fqdn ?? o[key];
  if (key === 'compose_domains') return composeDomains(o.docker_compose_domains);
  if (key === 'custom_labels') return typeof o.custom_labels === 'string' ? unb64(o.custom_labels) : o.custom_labels;
  return o[key] ?? o.settings?.[key];
}

const inBase64 = ['docker_compose_raw', 'dockerfile', 'custom_labels', ...dbConfs];

/** Changed fields in the shape Coolify accepts. */
export function encodeFields(body: Obj): Obj {
  const out: Obj = {};
  for (const [k, v] of Object.entries(body)) {
    if (k === 'compose_domains') {
      out.docker_compose_domains = String(v)
        .split('\n')
        .map((l) => l.trim().match(/^([^=\s]+)\s*=\s*(.*)$/))
        .filter((m) => !!m)
        .map((m) => ({ name: m![1], domain: m![2].trim() }));
    } else if (inBase64.includes(k) && typeof v === 'string' && v) out[k] = b64(v);
    else out[k] = v;
  }
  return out;
}

/** One container of a service. */
export function partGroups(part: 'applications' | 'databases'): Group[] {
  const base: Field[] = [{ key: 'human_name', label: 'Название' }, { key: 'description', label: 'Описание' }, { key: 'image', label: 'Образ' }];
  const both: Field[] = [
    { key: 'exclude_from_status', label: 'Не учитывать в состоянии сервиса', type: 'bool', hint: 'Для частей, которые выполняют работу и завершаются.' },
    { key: 'is_log_drain_enabled', label: 'Отправлять логи во внешнюю систему', type: 'bool' },
  ];
  if (part === 'databases')
    return [{ fields: [...base, { key: 'is_public', label: 'Открыть базу наружу', type: 'bool', hint: 'Без нужды не включайте.' }, { key: 'public_port', label: 'Внешний порт', type: 'number' }, ...both] }];
  return [
    {
      fields: [
        { key: 'url', label: 'Адреса', wide: true, placeholder: 'https://example.com', hint: 'Через запятую, вместе с https://. Если часть слушает не 80-й порт, допишите его: https://example.com:3000.' },
        ...base,
        { key: 'redirect', label: 'Адрес с www', type: 'select', options: redirects },
        { key: 'is_force_https_enabled', label: 'Всегда переводить на https', type: 'bool' },
        { key: 'is_gzip_enabled', label: 'Сжимать ответы', type: 'bool' },
        { key: 'is_stripprefix_enabled', label: 'Убирать путь из адреса', type: 'bool' },
        ...both,
      ],
    },
  ];
}

export const backupFields = (storages: [string, string][], isNew: boolean): Group[] => [
  {
    fields: [
      { key: 'frequency', label: 'Как часто', type: 'freq' },
      { key: 's3_storage_uuid', label: 'Копировать ещё и в хранилище', type: 'select', options: [['', 'нет, только на сервере'], ...storages], hint: storages.length ? undefined : 'Хранилище можно добавить в разделе «Хранилища копий».' },
      ...(isNew ? [{ key: 'backup_now', label: 'Первую копию сделать сейчас', type: 'bool' as const }] : []),
    ],
  },
];
export const retentionFields = (prefix = ''): Field[] => [
  { key: prefix + 'retention_amount_locally', label: 'Хранить на сервере, штук', type: 'number', hint: '0 — не ограничивать.' },
  { key: prefix + 'retention_days_locally', label: 'Хранить на сервере, дней', type: 'number', hint: '0 — не ограничивать.' },
  { key: prefix + 'retention_amount_s3', label: 'Хранить в хранилище, штук', type: 'number', hint: '0 — не ограничивать.' },
  { key: prefix + 'retention_days_s3', label: 'Хранить в хранилище, дней', type: 'number', hint: '0 — не ограничивать.' },
];

/** The chosen storage as the pair of fields Coolify wants. */
export function encodeBackup(body: Obj): Obj {
  const out = { ...body };
  if ('s3_storage_uuid' in out) {
    out.save_s3 = !!out.s3_storage_uuid;
    if (!out.s3_storage_uuid) {
      delete out.s3_storage_uuid;
      out.disable_local_backup = false;
    }
  }
  return out;
}

const events: [string, string][] = [
  ['deployment_failure', 'Деплой не удался'], ['deployment_success', 'Деплой прошёл'], ['status_change', 'Приложение остановилось или запустилось само'],
  ['restart_limit_reached', 'Приложение падает раз за разом'], ['backup_failure', 'Резервная копия не удалась'], ['backup_success', 'Резервная копия сделана'],
  ['scheduled_task_failure', 'Задача не удалась'], ['scheduled_task_success', 'Задача выполнена'], ['server_unreachable', 'Сервер пропал'], ['server_reachable', 'Сервер снова на связи'],
  ['server_disk_usage', 'Заканчивается место на диске'], ['server_patch', 'Есть обновления для сервера'], ['docker_cleanup_failure', 'Очистка Docker не удалась'],
  ['docker_cleanup_success', 'Очистка Docker прошла'], ['traefik_outdated', 'Устарел прокси'], ['image_vulnerabilities', 'В образе найдены уязвимости'],
];
export const channels: [string, string][] = [['telegram', 'Telegram'], ['email', 'Почта'], ['discord', 'Discord'], ['slack', 'Slack'], ['pushover', 'Pushover'], ['webhook', 'Свой адрес']];
const channelFields: Record<string, Field[]> = {
  telegram: [{ key: 'telegram_enabled', label: 'Присылать в Telegram', type: 'bool' }, { key: 'telegram_token', label: 'Токен бота', type: 'secret', hint: 'Его выдаёт @BotFather.' }, { key: 'telegram_chat_id', label: 'Номер чата', hint: 'Куда писать: ваш номер или номер группы.' }],
  discord: [{ key: 'discord_enabled', label: 'Присылать в Discord', type: 'bool' }, { key: 'discord_webhook_url', label: 'Адрес вебхука', type: 'secret', wide: true }],
  slack: [{ key: 'slack_enabled', label: 'Присылать в Slack', type: 'bool' }, { key: 'slack_webhook_url', label: 'Адрес вебхука', type: 'secret', wide: true }],
  pushover: [{ key: 'pushover_enabled', label: 'Присылать в Pushover', type: 'bool' }, { key: 'pushover_user_key', label: 'Ключ пользователя', type: 'secret' }, { key: 'pushover_api_token', label: 'Токен приложения', type: 'secret' }],
  webhook: [{ key: 'webhook_enabled', label: 'Отправлять на свой адрес', type: 'bool' }, { key: 'webhook_url', label: 'Адрес', type: 'secret', wide: true }],
  email: [
    { key: 'smtp_enabled', label: 'Отправлять через свой почтовый сервер', type: 'bool' },
    { key: 'smtp_recipients', label: 'Кому', placeholder: 'me@example.com', hint: 'Через запятую.' },
    { key: 'smtp_from_address', label: 'От кого: адрес' },
    { key: 'smtp_from_name', label: 'От кого: имя' },
    { key: 'smtp_host', label: 'Почтовый сервер', placeholder: 'smtp.example.com' },
    { key: 'smtp_port', label: 'Порт', type: 'number', placeholder: '587' },
    { key: 'smtp_encryption', label: 'Шифрование', type: 'select', options: [['starttls', 'STARTTLS'], ['tls', 'TLS'], ['none', 'без шифрования']] },
    { key: 'smtp_username', label: 'Логин' },
    { key: 'smtp_password', label: 'Пароль', type: 'secret' },
    { key: 'use_instance_email_settings', label: 'Взять почтовый сервер из настроек самого Coolify', type: 'bool' },
    { key: 'resend_enabled', label: 'Отправлять через Resend', type: 'bool' },
    { key: 'resend_api_key', label: 'Ключ Resend', type: 'secret' },
  ],
};
export function channelGroups(channel: string, o: Obj): Group[] {
  // Older versions know fewer events: offer only those the answer has.
  const has = events.map(([k, label]) => ({ key: `${k}_${channel}_notifications`, label, type: 'bool' as const })).filter((f) => f.key in o);
  return [{ title: 'Куда', fields: channelFields[channel] ?? [] }, { title: 'О чём сообщать', fields: has }];
}

export const serverGroups = (keys: [string, string][]): Group[] => [
  {
    title: 'Подключение',
    fields: [
      { key: 'name', label: 'Название' },
      { key: 'description', label: 'Описание' },
      { key: 'ip', label: 'Адрес', hint: 'IP или имя, по которому Coolify подключается к серверу.' },
      { key: 'port', label: 'Порт SSH', type: 'number' },
      { key: 'user', label: 'Пользователь' },
      ...(keys.length ? [{ key: 'private_key_uuid', label: 'Ключ', type: 'select' as const, options: [['', 'оставить прежний'] as [string, string], ...keys] }] : []),
      { key: 'connection_timeout', label: 'Ждать соединения, секунд', type: 'number' },
    ],
  },
  {
    title: 'Работа',
    fields: [
      { key: 'server_role', label: 'Для чего сервер', type: 'select', options: [['both', 'сборка и запуск'], ['deployment', 'только запуск'], ['build', 'только сборка']] },
      { key: 'wildcard_domain', label: 'Домен для временных адресов', placeholder: 'https://apps.example.com', hint: 'Новые приложения получат адреса вида имя.apps.example.com.' },
      { key: 'server_timezone', label: 'Часовой пояс', placeholder: 'Europe/Moscow', hint: 'По нему идут расписания копий и задач.' },
      { key: 'concurrent_builds', label: 'Сборок одновременно', type: 'number' },
      { key: 'dynamic_timeout', label: 'Предельное время деплоя, секунд', type: 'number' },
      { key: 'server_disk_usage_notification_threshold', label: 'Предупреждать, когда диск занят на, %', type: 'number' },
      { key: 'server_disk_usage_check_frequency', label: 'Проверять диск', type: 'freq' },
    ],
  },
];

export const proxyGroups: Group[] = [
  {
    fields: [
      { key: 'proxy_type', label: 'Какой прокси', type: 'select', options: [['traefik', 'Traefik'], ['caddy', 'Caddy'], ['nginx', 'Nginx'], ['none', 'никакой']], hint: 'После смены прокси сайты сервера ненадолго пропадут.' },
      { key: 'redirect_enabled', label: 'Показывать заглушку на неизвестных адресах', type: 'bool' },
      { key: 'redirect_url', label: 'Или переводить с них на', placeholder: 'https://example.com' },
      { key: 'generate_exact_labels', label: 'Метки только для выбранного прокси', type: 'bool' },
    ],
  },
];
export const cleanupGroups: Group[] = [
  {
    fields: [
      { key: 'docker_cleanup_frequency', label: 'Как часто', type: 'freq' },
      { key: 'docker_cleanup_threshold', label: 'Чистить, когда диск занят на, %', type: 'number' },
      { key: 'force_docker_cleanup', label: 'Чистить по расписанию, даже если места хватает', type: 'bool' },
      { key: 'delete_unused_networks', label: 'Удалять неиспользуемые сети', type: 'bool' },
      { key: 'delete_unused_volumes', label: 'Удалять неиспользуемые тома', type: 'bool', hint: 'Осторожно: в томе остановленного приложения могут лежать его данные.' },
      { key: 'disable_application_image_retention', label: 'Не хранить прежние версии приложений', type: 'bool', hint: 'Вернуться к прежней версии тогда нельзя.' },
    ],
  },
];
export const sentinelGroups: Group[] = [
  {
    fields: [
      { key: 'is_metrics_enabled', label: 'Собирать нагрузку: процессор и память', type: 'bool' },
      { key: 'sentinel_metrics_refresh_rate_seconds', label: 'Замерять каждые, секунд', type: 'number' },
      { key: 'sentinel_metrics_history_days', label: 'Хранить замеры, дней', type: 'number' },
      { key: 'sentinel_push_interval_seconds', label: 'Сообщать состояние каждые, секунд', type: 'number' },
      { key: 'sentinel_custom_url', label: 'Адрес Coolify для сервера', placeholder: 'http://host.docker.internal:8000' },
    ],
  },
];
export const drainGroups: Group[] = [
  { title: 'New Relic', fields: [{ key: 'is_logdrain_newrelic_enabled', label: 'Отправлять', type: 'bool' }, { key: 'logdrain_newrelic_license_key', label: 'Ключ', type: 'secret' }, { key: 'logdrain_newrelic_base_uri', label: 'Адрес' }] },
  { title: 'Axiom', fields: [{ key: 'is_logdrain_axiom_enabled', label: 'Отправлять', type: 'bool' }, { key: 'logdrain_axiom_dataset_name', label: 'Набор данных' }, { key: 'logdrain_axiom_api_key', label: 'Ключ', type: 'secret' }] },
  { title: 'Своя настройка Fluent Bit', fold: true, fields: [{ key: 'is_logdrain_custom_enabled', label: 'Отправлять', type: 'bool' }, { key: 'logdrain_custom_config', label: 'Настройка', type: 'area', rows: 8 }, { key: 'logdrain_custom_config_parser', label: 'Разбор строк', type: 'area', rows: 4 }] },
];
