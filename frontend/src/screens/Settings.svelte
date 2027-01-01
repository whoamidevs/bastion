<script lang="ts">
  import { app, toast, errText } from '../lib/state.svelte';
  import { api, refreshInfo, refreshServers, checkUpdate } from '../lib/events';
  import { config } from '../../wailsjs/go/models';
  import { onMount } from 'svelte';
  import { EventsOn } from '../../wailsjs/runtime/runtime';
  import { errLines } from '../lib/format';
  import { ArrowLeft, Trash2, Eraser, ShieldCheck, ShieldOff, RefreshCw } from 'lucide-svelte';
  import { torFirst } from '../lib/format';
  import LookPicker from '../components/LookPicker.svelte';

  let poll = $state(5);
  let watchdog = $state(5);
  let connect = $state(30);
  let torSocks = $state('127.0.0.1:9050');
  let torControl = $state('127.0.0.1:9051');

  let bridges = $state('auto');
  let bridgeLines = $state('');
  let torBusy = $state(false);
  let torStep = $state<{ percent: number; way: string } | null>(null);
  let torResult = $state<{ ok: boolean; text: string; raw?: string } | null>(null);
  const bridgeHint: Record<string, string> = {
    auto: 'Сначала обычное подключение. Если Tor заблокирован, Bastion Terminal сам перейдёт на мосты и запомнит, что сработало.',
    snowflake: 'Соединение идёт через компьютеры добровольцев. Его трудно заблокировать, но оно медленное.',
    obfs4: 'Общеизвестные мосты Tor Browser. Быстрые, но их адреса часто уже заблокированы.',
    meek: 'Соединение выглядит как обычный сайт. Самый медленный способ, на случай если остальные не работают.',
    custom: 'Мосты можно получить у бота @GetBridgesBot в Telegram или на bridges.torproject.org. Вставьте строки целиком, каждую с новой строки.',
  };
  onMount(() => EventsOn('tor:progress', (p: { percent: number; way: string }) => (torStep = p)));

  async function checkTor() {
    if (!app.info) return;
    torBusy = true;
    torStep = torResult = null;
    try {
      await api.SaveSettings(config.Settings.createFrom({ ...app.info.settings, TorBridges: bridges, TorBridgeLines: bridgeLines }));
      await refreshInfo();
      torResult = { ok: true, text: await api.TorCheck() };
    } catch (e) {
      const l = errLines(errText(e));
      torResult = { ok: false, text: l?.msg ?? errText(e), raw: l?.raw };
    } finally {
      torBusy = false;
      torStep = null;
    }
  }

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
    bridges = s.TorBridges || 'auto';
    bridgeLines = s.TorBridgeLines ?? '';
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

  const torOnly = $derived(!!app.info?.settings?.TorOnly);
  let confirmOff = $state(false);
  const aroundTor = $derived(app.servers.filter((sv) => !torFirst((app.info?.routes ?? []).find((r) => r.Name === (sv.Route || 'direct'))?.Hops)));
  async function setTorOnly(on: boolean) {
    if (!app.info) return;
    try {
      await api.SaveSettings(config.Settings.createFrom({ ...app.info.settings, TorOnly: on }));
      await refreshInfo();
      confirmOff = false;
      toast('ok', on ? 'Режим «Только через Tor» включён' : 'Режим «Только через Tor» выключен');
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
  let checking = $state(false);
  let checked = $state<{ ok: boolean; text: string; raw?: string } | null>(null);
  async function lookForUpdate() {
    checking = true;
    checked = null;
    try {
      const u = await checkUpdate();
      if (!u) checked = { ok: true, text: 'У вас последняя версия.' };
      else if (!u.ready) checked = { ok: true, text: `Версия ${u.version} вышла, но файл для вашей системы ещё готовится. Загляните чуть позже.` };
    } catch (e) {
      const l = errLines(errText(e));
      checked = { ok: false, text: l?.msg ?? errText(e), raw: l?.raw };
    } finally {
      checking = false;
    }
  }
  async function setAutoCheck(on: boolean) {
    if (!app.info) return;
    try {
      await api.SaveSettings(config.Settings.createFrom({ ...app.info.settings, NoUpdateCheck: !on }));
      await refreshInfo();
    } catch (e) {
      toast('error', errText(e));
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
  <div class="card anon" class:on={torOnly}>
    <div class="anon-head">
      {#if torOnly}<ShieldCheck size={20} />{:else}<ShieldOff size={20} />{/if}
      <div>
        <h3>Только через Tor {#if torOnly}<span class="pill violet">включено</span>{/if}</h3>
        <p class="muted">Защита от того, чтобы случайно показать свой настоящий адрес.</p>
      </div>
      <div class="anon-act">
        {#if !torOnly}
          <button class="btn primary" onclick={() => setTorOnly(true)}><ShieldCheck size={14} /> Включить</button>
        {:else if !confirmOff}
          <button class="btn" onclick={() => (confirmOff = true)}>Выключить…</button>
        {:else}
          <button class="btn" onclick={() => (confirmOff = false)}>Оставить</button>
          <button class="btn danger" onclick={() => setTorOnly(false)}>Выключить защиту</button>
        {/if}
      </div>
    </div>
    <ul class="anon-list">
      <li>Bastion Terminal не подключается никуда, кроме как через Tor: сервер, у которого маршрут идёт напрямую или через прокси мимо Tor, просто не подключится.</li>
      <li>Приложение не узнаёт ваш адрес и ни о чём не спрашивает интернет напрямую: страны, проверки и ожидание после перезагрузки тоже идут через Tor.</li>
      <li>Если сервер всё-таки увидит адрес не из сети Tor, соединение будет сразу разорвано, а в журнале появится запись.</li>
      <li>Если маршрут сервера удалён, Bastion Terminal не подключится вовсе (это работает всегда, не только в этом режиме).</li>
    </ul>
    {#if confirmOff}<p class="warn small">После выключения серверы с прямым маршрутом будут подключаться с вашего настоящего адреса, а приложение будет узнавать ваш адрес у api.ipify.org.</p>{/if}
    {#if torOnly && aroundTor.length}
      <p class="warn small">Не подключатся, пока не смените маршрут на Tor: {aroundTor.map((s) => s.Name).join(', ')}.</p>
    {/if}
    <p class="muted small">Защищает соединения Bastion Terminal, но не весь компьютер: сайт сервера, открытый в обычном браузере, увидит ваш адрес. И помните, что сервер, оформленный на вас, связан с вами и без IP.</p>
  </div>

  {#if app.info?.own_tor}
    <div class="card tor">
      <h3>Сеть Tor</h3>
      <p class="muted">Tor встроен в Bastion Terminal и включается сам, когда сервер подключается через Tor. Если у вас уже открыт Tor Browser, в режиме «подобрать самому» Bastion Terminal возьмёт его.</p>
      <div class="form" style="margin-top:12px">
        <label><span>Как подключаться к Tor</span>
          <select bind:value={bridges} disabled={torBusy}>
            <option value="auto">подобрать самому (рекомендуется)</option>
            <option value="snowflake">только через мосты Snowflake</option>
            <option value="obfs4">только через мосты obfs4</option>
            <option value="meek">только через мосты meek</option>
            <option value="custom">только через мои мосты</option>
          </select>
        </label>
        {#if bridges === 'custom'}
          <textarea class="mono" rows="4" bind:value={bridgeLines} disabled={torBusy} spellcheck="false" placeholder="obfs4 192.0.2.10:443 … cert=… iat-mode=0"></textarea>
        {/if}
      </div>
      <p class="muted small">{bridgeHint[bridges] ?? ''}</p>
      <div class="row" style="margin-top:12px">
        <button class="btn" onclick={checkTor} disabled={torBusy}><ShieldCheck size={14} /> {torBusy ? 'Подключаюсь…' : 'Сохранить и проверить'}</button>
        {#if torBusy && torStep}<span class="muted">{torStep.percent}% — {torStep.way}</span>{/if}
        {#if torResult}<span class:ok={torResult.ok} class:bad={!torResult.ok} title={torResult.raw ?? ''}>{torResult.text}</span>{/if}
      </div>
    </div>
  {/if}

  <div class="card look">
    <h3>Внешний вид</h3>
    <div class="look-in"><LookPicker /></div>
    <div class="row" style="margin-top:16px"><button class="btn" onclick={() => (app.setup = true)}>Пройти первую настройку заново</button></div>
  </div>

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

    {#if app.info?.can_update}
      <div class="card">
        <h3>Обновления</h3>
        <p class="muted">Сейчас установлена версия {app.info.version}. Новые версии Bastion Terminal берёт со своей страницы на GitHub{torOnly ? ' через Tor' : ''}. О серверах он ничего не сообщает, {torOnly ? 'а вместо вашего адреса GitHub видит адрес из сети Tor' : 'но GitHub, как любой сайт, видит ваш адрес'}.</p>
        <label class="auto"><input type="checkbox" checked={!app.info.settings.NoUpdateCheck} onchange={(e) => setAutoCheck(e.currentTarget.checked)} /> Проверять при каждом запуске</label>
        <div class="row" style="margin-top:12px">
          <button class="btn" onclick={lookForUpdate} disabled={checking}><RefreshCw size={14} /> {checking ? 'Проверяю…' : 'Проверить сейчас'}</button>
          {#if checked}<span class:ok={checked.ok} class:bad={!checked.ok} title={checked.raw ?? ''}>{checked.text}</span>{/if}
        </div>
      </div>
    {/if}

    <div class="card">
      <h3>Кеш</h3>
      <p class="muted">Bastion Terminal запоминает о каждом сервере профиль окружения (дистрибутив, файрвол, что установлено), последнюю оценку безопасности и адреса подключения, чтобы не проверять это при каждом входе. Если сервер изменился и данные устарели — очистите кеш: подключённые серверы будут проверены заново сразу. Профили серверов, маршруты, ключи и журнал не затрагиваются.</p>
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
    grid-template-columns: 200px minmax(0, 1fr);
    align-items: center;
    gap: 12px;
    color: var(--text-2);
    font-size: 12.5px;
  }
  label.auto {
    display: flex;
    gap: 8px;
    margin-top: 12px;
  }
  .small {
    font-size: 12px;
    margin-top: 12px;
  }
  .tor {
    margin: 0 0 16px;
  }
  .tor .row {
    flex-wrap: wrap;
  }
  .tor textarea {
    width: 100%;
    resize: vertical;
  }
  .look {
    margin: 0 0 16px;
  }
  .look-in {
    max-width: 620px;
  }
  .anon {
    margin-bottom: 16px;
  }
  .anon.on {
    border-color: var(--violet);
    background: linear-gradient(0deg, var(--violet-bg), var(--violet-bg)), var(--bg-1);
  }
  .anon-head {
    display: flex;
    align-items: flex-start;
    gap: 12px;
  }
  .anon-head > :global(svg) {
    color: var(--violet);
    margin-top: 2px;
    flex: none;
  }
  .anon-head h3 {
    margin-bottom: 2px;
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .anon-act {
    margin-left: auto;
    display: flex;
    gap: 8px;
    flex: none;
  }
  .anon-list {
    margin: 12px 0 0 32px;
    padding-left: 16px;
    color: var(--text-2);
    font-size: 12.5px;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .warn {
    color: var(--amber);
  }
</style>
