<script lang="ts">
  import { app, toast, errText } from '../lib/state.svelte';
  import { api, refreshInfo, refreshServers } from '../lib/events';
  import { config } from '../../wailsjs/go/models';
  import { ArrowLeft, Trash2, Eraser } from 'lucide-svelte';

  let poll = $state(5);
  let watchdog = $state(5);
  let connect = $state(30);
  let torSocks = $state('127.0.0.1:9050');
  let torControl = $state('127.0.0.1:9051');

  let routeName = $state('');
  let routeSpec = $state('');
  let routePassEnv = $state('');
  let routeJumpKey = $state('');

  $effect(() => {
    const s = app.info?.settings;
    if (!s) return;
    poll = Math.round(s.PollInterval / 1e9);
    watchdog = Math.round(s.WatchdogTimeout / 60e9);
    connect = Math.round(s.ConnectTimeout / 1e9);
    torSocks = s.TorSocks;
    torControl = s.TorControl;
  });

  async function save() {
    if (!app.info) return;
    const s = config.Settings.createFrom({
      ...app.info.settings,
      PollInterval: poll * 1e9,
      WatchdogTimeout: watchdog * 60e9,
      ConnectTimeout: connect * 1e9,
      TorSocks: torSocks,
      TorControl: torControl,
      Theme: app.theme,
    });
    try {
      await api.SaveSettings(s);
      await refreshInfo();
      toast('ok', 'Настройки сохранены');
    } catch (e) {
      toast('error', errText(e));
    }
  }

  async function addRoute() {
    try {
      await api.SaveRoute(routeName, routeSpec, routePassEnv, routeJumpKey);
      routeName = routeSpec = routePassEnv = routeJumpKey = '';
      await refreshInfo();
      toast('ok', 'Маршрут сохранён');
    } catch (e) {
      toast('error', errText(e));
    }
  }
  async function delRoute(name: string) {
    try {
      await api.DeleteRoute(name);
      await refreshInfo();
    } catch (e) {
      toast('error', errText(e));
    }
  }
  async function importCfg() {
    try {
      const n = await api.ImportSSHConfig('');
      toast('ok', `Импортировано серверов: ${n}`);
      await refreshServers();
    } catch (e) {
      toast('error', errText(e));
    }
  }
  let clearing = $state(false);
  async function clearCache() {
    clearing = true;
    try {
      const r = await api.ClearCache();
      await refreshServers();
      toast('ok', r.servers ? `Кеш очищен: забыты данные ${r.servers} ${r.servers === 1 ? 'сервера' : 'серверов'}` : 'Кеш очищен');
    } catch (e) {
      toast('error', errText(e));
    } finally {
      clearing = false;
    }
  }
  function back() {
    app.view = app.servers.length ? 'server' : 'welcome';
    if (!app.selected && app.servers.length) app.selected = app.servers[0].ID;
  }
</script>

<header class="bar" style="--wails-draggable: drag">
  <button class="btn ghost sm" onclick={back} style="--wails-draggable: no-drag"><ArrowLeft size={14} /> Назад</button>
  <h1>Настройки</h1>
</header>
<section class="content">
  <div class="grid-2">
    <div class="card">
      <h3>Подключение</h3>
      <div class="form">
        <label><span>Обновлять статистику каждые, с</span><input type="number" min="2" max="60" bind:value={poll} /></label>
        <label><span>Автооткат, если не подтвердить, мин</span><input type="number" min="1" max="60" bind:value={watchdog} /></label>
        <label><span>Таймаут подключения, с</span><input type="number" min="5" max="300" bind:value={connect} /></label>
        <label><span>Адрес Tor (SOCKS)</span><input class="mono" bind:value={torSocks} placeholder="127.0.0.1:9050" /></label>
        <label><span>Порт управления Tor</span><input class="mono" bind:value={torControl} placeholder="127.0.0.1:9051" /></label>
        <div class="row" style="justify-content:flex-end"><button class="btn primary" onclick={save}>Сохранить</button></div>
      </div>
      <p class="muted small">Файлы: <span class="mono selectable">{app.info?.config_dir}</span></p>
    </div>

    <div class="card">
      <h3>Маршруты</h3>
      <table class="table compact">
        <tbody>
          {#each app.info?.routes ?? [] as r (r.Name)}
            <tr>
              <td><b>{r.Name}</b></td>
              <td class="mono muted">{(r.Hops ?? []).map((h) => (h.Addr ? `${h.Kind}(${h.Addr})` : h.Kind)).join(' → ')}</td>
              <td style="text-align:right">
                {#if r.Name !== 'direct' && r.Name !== 'tor'}
                  <button class="btn ghost icon sm" onclick={() => delRoute(r.Name)}><Trash2 size={13} /></button>
                {/if}
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
      <div class="form" style="margin-top:14px">
        <label><span>Имя</span><input bind:value={routeName} placeholder="office-tor" /></label>
        <label><span>Цепочка узлов</span><input class="mono" bind:value={routeSpec} placeholder="socks5://user@10.0.0.5:1080,tor,jump://admin@bastion.example:22" /></label>
        <label><span>Переменная с паролем прокси</span><input class="mono" bind:value={routePassEnv} placeholder="PROXY_PASS" /></label>
        <label><span>Ключ для jump-host</span><input class="mono" bind:value={routeJumpKey} placeholder="~/.ssh/id_ed25519" /></label>
        <div class="row" style="justify-content:flex-end"><button class="btn" onclick={addRoute} disabled={!routeName || !routeSpec}>Добавить маршрут</button></div>
      </div>
      <p class="muted small">Звенья по порядку от вас к серверу: <span class="mono">direct · tor · tor://host:port · socks5://[user@]host:port · http://[user@]host:port · jump://user@host[:port]</span>. Имена хостов резолвит прокси, локальных DNS-запросов нет.</p>
    </div>

    <div class="card">
      <h3>Кеш</h3>
      <p class="muted">Bastion запоминает о каждом сервере профиль окружения (дистрибутив, файрвол, что установлено), последнюю оценку безопасности и адреса подключения, чтобы не проверять это при каждом входе. Если сервер изменился и данные устарели — очистите кеш: подключённые серверы будут проверены заново сразу. Профили серверов, маршруты, ключи и журнал не затрагиваются.</p>
      <div class="row" style="margin-top:12px"><button class="btn" onclick={clearCache} disabled={clearing}><Eraser size={14} /> {clearing ? 'Очищаю…' : 'Очистить кеш'}</button></div>
    </div>

    <div class="card">
      <h3>Импорт</h3>
      <p class="muted">Импортировать хосты из <span class="mono">~/.ssh/config</span> (HostName, User, Port, IdentityFile, ProxyJump). Секреты не копируются.</p>
      <div class="row" style="margin-top:12px"><button class="btn" onclick={importCfg}>Импортировать</button></div>
    </div>
  </div>
</section>

<style>
  .bar {
    display: flex;
    align-items: center;
    gap: 14px;
    padding: 0 22px 0 22px;
    height: var(--topbar-h);
    border-bottom: 1px solid var(--border);
    background: var(--bg-1);
  }
  .content {
    flex: 1;
    overflow: auto;
    padding: 18px 22px;
  }
  .form {
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
  label {
    display: grid;
    grid-template-columns: 200px 1fr;
    align-items: center;
    gap: 12px;
    color: var(--text-2);
    font-size: 12.5px;
  }
  .small {
    font-size: 12px;
    margin-top: 12px;
  }
</style>
