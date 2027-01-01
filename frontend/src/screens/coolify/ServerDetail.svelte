<script lang="ts">
  import { glide } from '../../lib/motion';
  import { cf, listOf, query, b64, when, stateOf, stateClass, stateLabel } from '../../lib/coolify';
  import { serverGroups, proxyGroups, cleanupGroups, sentinelGroups, drainGroups } from '../../lib/coolify-fields';
  import { toast, errText } from '../../lib/state.svelte';
  import SettingsForm from './SettingsForm.svelte';
  import Entities from './Entities.svelte';
  import SharedVars from './SharedVars.svelte';
  import { ArrowLeft, Settings2, Network, Eraser, Package, Activity, ScrollText, Waypoints, KeyRound, TriangleAlert, RotateCw, Play, ShieldCheck, Cloud } from 'lucide-svelte';

  let { server, uuid, name, onclose }: { server: string; uuid: string; name: string; onclose: () => void } = $props();

  type Tab = 'main' | 'proxy' | 'cleanup' | 'networks' | 'registries' | 'sentinel' | 'drains' | 'tunnel' | 'envs' | 'danger';
  const tabs: [Tab, string, any][] = [['main', 'Настройки', Settings2], ['proxy', 'Прокси', Waypoints], ['cleanup', 'Очистка Docker', Eraser], ['networks', 'Сети', Network], ['registries', 'Реестры образов', Package], ['sentinel', 'Наблюдение', Activity], ['drains', 'Отправка логов', ScrollText], ['tunnel', 'Cloudflare Tunnel', Cloud], ['envs', 'Общие переменные', KeyRound], ['danger', 'Удаление', TriangleAlert]];
  let tab = $state<Tab>('main');
  const base = $derived(`/servers/${uuid}`);

  let srv = $state<Record<string, any> | null>(null);
  let keys = $state<[string, string][]>([]);
  let busy = $state(false);
  let ask = $state('');
  let conf = $state<{ was: string; now: string } | null>(null);
  let runs = $state<any[] | null>(null);
  let del = $state({ force: false, wipe: false, typed: '' });

  async function load() {
    try {
      const [s, k] = await Promise.all([cf(server, 'GET', base), cf(server, 'GET', '/security/keys')]);
      srv = s;
      keys = listOf(k).map((x) => [x.uuid, x.name]);
    } catch (e) {
      toast('error', errText(e), 9000);
    }
  }
  $effect(() => {
    void base;
    void load();
  });
  async function loadConf() {
    try {
      const p = await cf<any>(server, 'GET', `${base}/proxy`);
      conf = { was: p?.configuration ?? '', now: p?.configuration ?? '' };
    } catch {
      conf = null;
    }
  }
  async function loadRuns() {
    try {
      runs = listOf(await cf(server, 'GET', `${base}/docker-cleanup/executions`), 'executions');
    } catch {
      runs = [];
    }
  }
  $effect(() => {
    if (tab === 'proxy') void loadConf();
    if (tab === 'cleanup') void loadRuns();
  });

  async function act(what: string, fn: () => Promise<unknown>, after?: () => void) {
    busy = true;
    ask = '';
    try {
      await fn();
      toast('ok', what, 8000);
      after?.();
    } catch (e) {
      toast('error', errText(e), 12000);
    } finally {
      busy = false;
    }
  }
  const reachable = $derived(srv?.is_reachable ?? srv?.settings?.is_reachable);
  const remove = () => act(`Сервер «${name}» удалён из Coolify.`, () => cf(server, 'DELETE', base + query({ force: del.force, remove_resources_from_server: del.force && del.wipe })), onclose);
</script>

<div class="cf-bar">
  <button class="btn sm ghost" onclick={onclose}><ArrowLeft size={14} /> к списку</button>
  <h2>{srv?.name ?? name}</h2>
  {#if srv && reachable !== undefined}<span class="pill {reachable ? 'mint' : 'rose'}">{reachable ? 'на связи' : 'нет связи'}</span>{/if}
  <span class="grow"></span>
  <button class="btn sm ghost" onclick={() => act('Coolify проверяет сервер. Это занимает минуту-другую.', () => cf(server, 'POST', `${base}/validate`), () => setTimeout(load, 8000))} disabled={busy}><ShieldCheck size={13} /> проверить связь</button>
</div>
<nav class="cf-subnav" use:glide>
  {#each tabs as [id, label, Icon]}<button class="cf-sub" class:active={tab === id} onclick={() => ((tab = id), (ask = ''))}><Icon size={14} /> {label}</button>{/each}
</nav>

<div class="card fade-in">
  {#if tab === 'main'}
    {#key keys.length}
      <SettingsForm {server} path={base} groups={() => serverGroups(keys)} read={(o, k) => (k === 'private_key_uuid' ? '' : (o[k] ?? o.settings?.[k]))} onsaved={load} note="Если меняли адрес, порт или ключ, нажмите «проверить связь»." />
    {/key}
    <div class="more">
      <b>На сервере нет Docker?</b>
      <p class="muted">Coolify поставит Docker и всё, что ему нужно, и запустит прокси.</p>
      {#if ask === 'install'}<div class="cf-confirm calm"><span>Поставить недостающее? Docker при этом может перезапуститься, и всё, что в нём работает, ненадолго остановится.</span><button class="btn sm" onclick={() => (ask = '')}>Отмена</button><button class="btn sm primary" onclick={() => act('Coolify готовит сервер. Это несколько минут.', () => cf(server, 'POST', `${base}/validate`, { install: true }), () => setTimeout(load, 15000))}>Поставить</button></div>
      {:else}<button class="btn sm" onclick={() => (ask = 'install')} disabled={busy}>поставить недостающее</button>{/if}
    </div>
    <div class="more">
      <b>Сервер переустановлен?</b>
      <p class="muted">Coolify помнит ключ, по которому узнаёт сервер, и после переустановки откажется подключаться. Сбрасывайте его, только если знаете, почему он сменился.</p>
      {#if ask === 'hostkey'}<div class="cf-confirm"><span>Забыть прежний ключ сервера и поверить тому, который он покажет при следующем подключении?</span><button class="btn sm" onclick={() => (ask = '')}>Отмена</button><button class="btn sm danger" onclick={() => act('Ключ сброшен. Проверьте связь.', () => cf(server, 'POST', `${base}/host-key/reset`))}>Забыть ключ</button></div>
      {:else}<button class="btn sm" onclick={() => (ask = 'hostkey')} disabled={busy}>забыть прежний ключ сервера</button>{/if}
    </div>
  {:else if tab === 'proxy'}
    <p class="muted intro">Прокси принимает посетителей сайтов и раздаёт сертификаты https. {#if srv?.proxy?.status}Сейчас: <span class="pill {stateClass(stateOf(srv.proxy.status).state)}">{stateLabel(srv.proxy.status)}</span>{/if}</p>
    <SettingsForm {server} path={`${base}/proxy`} groups={() => proxyGroups} read={(o, k) => (k === 'proxy_type' ? String(o[k] ?? 'none').toLowerCase() : o[k])} onsaved={() => (void load(), void loadConf())} />
    <div class="more">
      {#if ask === 'proxy'}<div class="cf-confirm calm"><span>Перезапустить прокси? Сайты этого сервера будут недоступны несколько секунд.</span><button class="btn sm" onclick={() => (ask = '')}>Отмена</button><button class="btn sm primary" onclick={() => act('Прокси перезапускается.', () => cf(server, 'POST', `${base}/proxy/restart`), () => setTimeout(load, 6000))}>Перезапустить</button></div>
      {:else}<button class="btn sm" onclick={() => (ask = 'proxy')} disabled={busy}><RotateCw size={13} /> перезапустить прокси</button>{/if}
    </div>
    {#if conf?.was}
      <details class="more"><summary>Файл настроек прокси (Docker Compose)</summary>
        <textarea class="mono" rows="18" spellcheck="false" aria-label="Файл настроек прокси" bind:value={conf.now}></textarea>
        <div class="cf-bar"><span class="muted small grow">Ошибка в этом файле остановит все сайты сервера. Подействует после перезапуска прокси.</span><button class="btn sm" onclick={() => conf && (conf.now = conf.was)} disabled={conf.now === conf.was}>Вернуть как было</button><button class="btn sm primary" onclick={() => act('Файл сохранён. Перезапустите прокси.', () => cf(server, 'PUT', `${base}/proxy/configuration`, { configuration: b64(conf!.now) }), loadConf)} disabled={busy || conf.now === conf.was || !conf.now.trim()}>Сохранить</button></div>
      </details>
    {/if}
  {:else if tab === 'cleanup'}
    <SettingsForm {server} path={`${base}/docker-cleanup`} groups={() => cleanupGroups} />
    <div class="more">
      <div class="cf-bar"><b>Прошлые очистки</b><span class="grow"></span><button class="btn sm" onclick={() => (ask = ask === 'cleanup' ? '' : 'cleanup')} disabled={busy}><Play size={13} /> очистить сейчас</button></div>
      {#if ask === 'cleanup'}<div class="cf-confirm calm"><span>Удалить неиспользуемые образы и остановленные контейнеры? Тома с данными не трогаются.</span><button class="btn sm" onclick={() => (ask = '')}>Отмена</button><button class="btn sm primary" onclick={() => act('Очистка запущена.', () => cf(server, 'POST', `${base}/docker-cleanup/run`, { delete_unused_volumes: false, delete_unused_networks: false }), () => setTimeout(loadRuns, 5000))}>Очистить</button></div>{/if}
      {#if !runs}<div class="cf-spin"></div>{:else if runs.length === 0}<p class="muted">Очисток ещё не было.</p>{:else}
        {#each runs.slice(0, 10) as r (r.uuid)}<div class="run"><span class="cf-nowrap">{when(r.created_at)}</span><span class="pill {r.status === 'success' ? 'mint' : r.status === 'failed' ? 'rose' : 'sky'}">{r.status === 'success' ? 'готово' : r.status === 'failed' ? 'ошибка' : 'идёт'}</span></div>{/each}
      {/if}
    </div>
  {:else if tab === 'networks'}
    <Entities {server} path={`${base}/destinations`} itemPath={(d) => `/destinations/${d.uuid}`} about="Сети Docker, в которых Coolify запускает приложения. Приложения из разных сетей не видят друг друга." addLabel="сеть" name={(d) => d.name} sub={(d) => d.network}
      fields={(d) => [{ fields: d ? [{ key: 'name', label: 'Название' }] : [{ key: 'name', label: 'Название' }, { key: 'network', label: 'Имя сети Docker', required: true, placeholder: 'internal', hint: 'Сети с таким именем на сервере ещё не должно быть.' }] }]}
      deleteText={(d) => `Удалить сеть «${d.name}»? Coolify откажет, если в ней что-то работает.`} />
  {:else if tab === 'registries'}
    <Entities {server} path={`${base}/registries`} keys={['registries']} id={(r) => r.registry} name={(r) => r.registry} sub={(r) => r.username ?? ''} about="Вход нужен, чтобы скачивать образы из закрытых реестров. Пароль хранится на сервере в настройках Docker." addLabel="войти в реестр" empty="Входа в реестры нет."
      pill={(r) => (r.logged_in ? ['mint', 'вход выполнен'] : ['dim', 'без входа'])} canEdit={false} canDelete={(r) => r.logged_in}
      fields={() => [{ fields: [{ key: 'registry', label: 'Реестр', required: true, placeholder: 'ghcr.io', hint: 'Для Docker Hub — docker.io.' }, { key: 'username', label: 'Логин', required: true }, { key: 'password', label: 'Пароль или токен', type: 'secret', required: true }] }]}
      deleteText={(r) => `Выйти из ${r.registry}? Закрытые образы оттуда перестанут скачиваться.`}
      extras={[{ label: 'проверить', show: (r) => r.logged_in, run: async (r) => (await cf(server, 'POST', `${base}/registries/${encodeURIComponent(r.registry)}/check`), `Вход в ${r.registry} работает.`) }]} />
  {:else if tab === 'sentinel'}
    <p class="muted intro">Небольшая программа Coolify на сервере: сообщает ему состояние контейнеров и нагрузку.</p>
    <SettingsForm {server} path={`${base}/sentinel`} groups={() => sentinelGroups} />
  {:else if tab === 'drains'}
    <p class="muted intro">Coolify может пересылать логи приложений во внешнюю систему. Включить пересылку нужно и здесь, и в настройках самого приложения.</p>
    <SettingsForm {server} path={`${base}/log-drains`} groups={() => drainGroups} />
  {:else if tab === 'tunnel'}
    <p class="muted intro">Отметка для Coolify, что сервер доступен через Cloudflare Tunnel. Сам туннель она не устанавливает: он уже должен работать.</p>
    <SettingsForm {server} path={`${base}/cloudflare-tunnel`} groups={() => [{ fields: [{ key: 'is_cloudflare_tunnel', label: 'Сервер за Cloudflare Tunnel', type: 'bool' }] }]} onsaved={load} />
  {:else if tab === 'envs'}
    <SharedVars {server} path={`${base}/envs`} scope="server" />
  {:else if tab === 'danger'}
    <h4 class="bad">Убрать «{srv?.name ?? name}» из Coolify</h4>
    {#if srv?.is_coolify_host}
      <p class="muted">На этом сервере стоит сам Coolify, убрать его нельзя.</p>
    {:else}
    <p class="muted">Сервер продолжит работать, Coolify только перестанет им управлять.</p>
    <div class="dels">
      <label><input type="checkbox" bind:checked={del.force} /> <span>Убрать из Coolify и все приложения, базы и сервисы этого сервера<small class="muted">Если на нём что-то есть, без этой отметки Coolify откажется.</small></span></label>
      {#if del.force}<label><input type="checkbox" bind:checked={del.wipe} /> <span>Стереть их и на самом сервере: контейнеры, тома и файлы<small class="bad">Данные баз и приложений пропадут, вернуть их будет нельзя. Без отметки всё останется работать на сервере само по себе.</small></span></label>{/if}
    </div>
    <label class="typed"><span>Чтобы подтвердить, введите название: <b class="selectable">{srv?.name ?? name}</b></span><input type="text" autocomplete="off" spellcheck="false" bind:value={del.typed} /></label>
    <button class="btn danger" onclick={remove} disabled={busy || del.typed.trim() !== String(srv?.name ?? name).trim()}>Убрать сервер</button>
    {/if}
  {/if}
</div>

<style>
  h2 {
    margin: 0;
    font-size: 17px;
  }
  h4 {
    margin: 0 0 6px;
  }
  .small {
    font-size: 12px;
  }
  .intro {
    margin: 0 0 14px;
  }
  .more {
    margin-top: 18px;
    padding-top: 14px;
    border-top: 1px solid var(--border);
  }
  .more p {
    margin: 4px 0 8px;
  }
  summary {
    cursor: pointer;
    color: var(--text-3);
  }
  textarea {
    width: 100%;
    margin: 10px 0;
    font-size: 12px;
    resize: vertical;
  }
  .run {
    display: flex;
    gap: 10px;
    align-items: center;
    padding: 3px 0;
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
