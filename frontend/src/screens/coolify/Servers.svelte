<script lang="ts">
  import { cf, listOf, stateOf, stateClass, stateLabel } from '../../lib/coolify';
  import { toast, errText } from '../../lib/state.svelte';
  import { RefreshCw, ShieldCheck, RotateCw, Eraser, Globe, Boxes, Server as ServerIcon } from 'lucide-svelte';

  let { server }: { server: string } = $props();

  type Srv = { uuid: string; name: string; description?: string | null; ip?: string; user?: string; port?: number; is_reachable?: boolean; is_usable?: boolean; settings?: Record<string, any>; proxy?: Record<string, any>; proxy_type?: string };
  let servers = $state<Srv[] | null>(null);
  let err = $state('');
  let busy = $state(false);
  let acting = $state('');
  let confirm = $state<{ uuid: string; action: string; text: string; button: string } | null>(null);
  let panel = $state<{ uuid: string; kind: 'domains' | 'resources'; rows: any[] | null } | null>(null);

  const reach = (s: Srv) => s.is_reachable ?? s.settings?.is_reachable;
  const usable = (s: Srv) => s.is_usable ?? s.settings?.is_usable;

  async function load() {
    busy = true;
    try {
      servers = listOf(await cf(server, 'GET', '/servers'));
      err = '';
    } catch (e) {
      err = errText(e);
    } finally {
      busy = false;
    }
  }
  $effect(() => {
    void server;
    void load();
  });

  const acts: Record<string, { path: string; done: string }> = {
    validate: { path: 'validate', done: 'Coolify проверяет связь с сервером. Обновите список через минуту.' },
    proxy: { path: 'proxy/restart', done: 'Прокси перезапускается.' },
    cleanup: { path: 'docker-cleanup/run', done: 'Очистка Docker запущена.' },
  };
  async function run(s: Srv, action: string) {
    confirm = null;
    acting = `${action}:${s.uuid}`;
    try {
      await cf(server, 'POST', `/servers/${s.uuid}/${acts[action].path}`);
      toast('ok', acts[action].done, 7000);
      setTimeout(() => void load(), 4000);
    } catch (e) {
      toast('error', errText(e), 10000);
    } finally {
      acting = '';
    }
  }
  async function show(s: Srv, kind: 'domains' | 'resources') {
    if (panel?.uuid === s.uuid && panel.kind === kind) {
      panel = null;
      return;
    }
    panel = { uuid: s.uuid, kind, rows: null };
    try {
      const rows = listOf(await cf(server, 'GET', `/servers/${s.uuid}/${kind}`));
      if (panel?.uuid === s.uuid && panel.kind === kind) panel = { ...panel, rows };
    } catch (e) {
      if (panel?.uuid === s.uuid) (panel = null), toast('error', errText(e), 9000);
    }
  }
  const typeLabel = (t?: string) => (t === 'application' ? 'приложение' : t === 'service' ? 'сервис' : t?.startsWith('standalone-') ? 'база ' + t.slice(11) : (t ?? ''));
</script>

<div class="cf-bar">
  <p class="muted" style="margin:0">Серверы, на которые Coolify выкладывает приложения. Добавить новый сервер можно в самой панели Coolify: для этого нужен его SSH-ключ.</p>
  <span class="grow"></span>
  <button class="btn sm ghost icon" title="Обновить" onclick={load} disabled={busy}><RefreshCw size={13} class={busy ? 'spin' : ''} /></button>
</div>
<div class="card">
  {#if err}
    <p class="bad small selectable" style="white-space:pre-wrap">{err}</p>
  {:else if !servers}
    <div class="cf-spin"></div>
  {:else if servers.length === 0}
    <p class="muted">Серверов нет.</p>
  {:else}
    <div class="table-wrap">
      <table class="table compact">
        <thead><tr><th>Сервер</th><th>Связь</th><th>Прокси</th><th></th></tr></thead>
        <tbody>
          {#each servers as s (s.uuid)}
            {@const r = reach(s)}
            <tr>
              <td><b><ServerIcon size={13} /> {s.name}</b><div class="muted small mono cf-nowrap">{s.user ?? 'root'}@{s.ip}{s.port ? ':' + s.port : ''}</div></td>
              <td class="cf-nowrap">
                {#if r === undefined}<span class="pill dim">неизвестно</span>
                {:else if r && usable(s) !== false}<span class="pill mint">на связи</span>
                {:else if r}<span class="pill amber">на связи, Docker не готов</span>
                {:else}<span class="pill rose">нет связи</span>{/if}
              </td>
              <td class="cf-nowrap">
                {#if s.proxy?.type || s.proxy_type}<span class="mono small">{(s.proxy?.type ?? s.proxy_type ?? '').toLowerCase()}</span>{/if}
                {#if s.proxy?.status}<span class="pill {stateClass(stateOf(s.proxy.status).state)}">{stateLabel(s.proxy.status)}</span>{/if}
              </td>
              <td class="cf-actions"><div class="cf-acts">
                <button class="btn sm ghost" onclick={() => run(s, 'validate')} disabled={!!acting}><ShieldCheck size={13} /> проверить</button>
                <button class="btn sm ghost" onclick={() => (confirm = { uuid: s.uuid, action: 'proxy', text: `Перезапустить прокси на «${s.name}»? Все сайты этого сервера будут недоступны несколько секунд.`, button: 'Перезапустить' })} disabled={!!acting}><RotateCw size={13} /> прокси</button>
                <button class="btn sm ghost" onclick={() => (confirm = { uuid: s.uuid, action: 'cleanup', text: `Очистить Docker на «${s.name}»? Coolify удалит неиспользуемые образы и остановленные контейнеры, чтобы освободить место.`, button: 'Очистить' })} disabled={!!acting}><Eraser size={13} /> очистка</button>
                <button class="btn sm ghost" class:active={panel?.uuid === s.uuid && panel.kind === 'domains'} onclick={() => show(s, 'domains')}><Globe size={13} /> адреса</button>
                <button class="btn sm ghost" class:active={panel?.uuid === s.uuid && panel.kind === 'resources'} onclick={() => show(s, 'resources')}><Boxes size={13} /> что на нём</button>
              </div></td>
            </tr>
            {#if confirm?.uuid === s.uuid}
              <tr><td colspan="4"><div class="cf-confirm calm"><span>{confirm.text}</span><button class="btn sm" onclick={() => (confirm = null)}>Отмена</button><button class="btn sm primary" onclick={() => confirm && run(s, confirm.action)}>{confirm.button}</button></div></td></tr>
            {/if}
            {#if panel?.uuid === s.uuid}
              <tr><td colspan="4">
                <div class="cf-box" style="padding:8px 12px">
                  {#if !panel.rows}<div class="cf-spin"></div>
                  {:else if panel.rows.length === 0}<p class="muted small">Пусто.</p>
                  {:else if panel.kind === 'domains'}
                    {#each panel.rows as d}
                      <div class="row" style="gap:10px;align-items:baseline"><span class="mono muted">{d.ip}</span><span class="mono selectable">{(d.domains ?? []).join(', ')}</span></div>
                    {/each}
                  {:else}
                    <table class="table compact"><tbody>
                      {#each panel.rows as x (x.uuid)}
                        <tr><td><b>{x.name}</b></td><td class="muted">{typeLabel(x.type)}</td><td><span class="pill {stateClass(stateOf(x.status).state)}">{stateLabel(x.status)}</span></td></tr>
                      {/each}
                    </tbody></table>
                  {/if}
                </div>
              </td></tr>
            {/if}
          {/each}
        </tbody>
      </table>
    </div>
  {/if}
</div>

<style>
  .small {
    font-size: 12px;
  }
  .btn.active {
    color: var(--accent);
  }
  b {
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }
</style>
