<script lang="ts">
  import { cf, listOf, stateOf, stateClass, stateLabel } from '../../lib/coolify';
  import { toast, errText } from '../../lib/state.svelte';
  import Fields, { type Group } from './Fields.svelte';
  import ServerDetail from './ServerDetail.svelte';
  import { RefreshCw, Globe, Boxes, Plus, Settings2, Server as ServerIcon } from 'lucide-svelte';

  let { server }: { server: string } = $props();

  type Srv = { uuid: string; name: string; description?: string | null; ip?: string; user?: string; port?: number; is_reachable?: boolean; is_usable?: boolean; settings?: Record<string, any>; proxy?: Record<string, any>; proxy_type?: string };
  let servers = $state<Srv[] | null>(null);
  let err = $state('');
  let busy = $state(false);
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
  let opened = $state<Srv | null>(null);
  let adding = $state<Record<string, any> | null>(null);
  let keys = $state<[string, string][]>([]);
  const form = $derived<Group[]>([
    {
      fields: [
        { key: 'name', label: 'Название', required: true },
        { key: 'ip', label: 'Адрес', required: true, placeholder: '203.0.113.10' },
        { key: 'port', label: 'Порт SSH', type: 'number', required: true },
        { key: 'user', label: 'Пользователь', required: true, hint: 'root или пользователь с sudo без пароля.' },
        { key: 'private_key_uuid', label: 'Ключ, которым входить', type: 'select', required: true, options: keys, hint: 'Его открытая часть уже должна быть на этом сервере. Создать ключ можно в разделе «Ключи и репозитории».' },
        { key: 'server_role', label: 'Для чего сервер', type: 'select', options: [['both', 'сборка и запуск'], ['deployment', 'только запуск'], ['build', 'только сборка']] },
      ],
    },
  ]);
  const missing = $derived(adding ? form[0].fields.filter((f) => f.required && !String(adding![f.key] ?? '').trim()).map((f) => f.label) : []);
  async function startAdd() {
    if (adding) {
      adding = null;
      return;
    }
    try {
      keys = listOf(await cf(server, 'GET', '/security/keys')).map((k) => [k.uuid, k.name]);
      adding = { name: '', ip: '', port: 22, user: 'root', private_key_uuid: keys[0]?.[0] ?? '', server_role: 'both' };
    } catch (e) {
      toast('error', errText(e), 9000);
    }
  }
  async function add() {
    if (!adding) return;
    busy = true;
    try {
      const r = await cf<any>(server, 'POST', '/servers', { ...adding, name: adding.name.trim(), ip: adding.ip.trim(), user: adding.user.trim(), port: Number(adding.port) });
      adding = null;
      if (r?.uuid) await cf(server, 'POST', `/servers/${r.uuid}/validate`, { install: true });
      toast('ok', 'Сервер добавлен. Coolify проверяет связь и ставит Docker, если его нет: это несколько минут.', 9000);
    } catch (e) {
      toast('error', errText(e), 12000);
    } finally {
      busy = false;
    }
    await load();
  }
  const typeLabel = (t?: string) => (t === 'application' ? 'приложение' : t === 'service' ? 'сервис' : t?.startsWith('standalone-') ? 'база ' + t.slice(11) : (t ?? ''));
</script>

{#if opened}
  {#key opened.uuid}
    <ServerDetail {server} uuid={opened.uuid} name={opened.name} onclose={() => ((opened = null), void load())} />
  {/key}
{:else}
<div class="cf-bar">
  <p class="muted" style="margin:0">Серверы, на которые Coolify выкладывает приложения. Нажмите на название, чтобы открыть настройки, прокси и сети.</p>
  <span class="grow"></span>
  <button class="btn sm" onclick={startAdd} disabled={busy}><Plus size={13} /> сервер</button>
  <button class="btn sm ghost icon" title="Обновить" onclick={load} disabled={busy}><RefreshCw size={13} class={busy ? 'spin' : ''} /></button>
</div>
{#if adding}
  <div class="card add">
    <Fields groups={form} bind:values={adding} disabled={busy} />
    <div class="cf-bar" style="margin:12px 0 0"><span class="muted small grow">{missing.length ? `Заполните: ${missing.join(', ')}.` : 'Coolify подключится к серверу и поставит на него Docker, если его нет.'}</span><button class="btn sm" onclick={() => (adding = null)} disabled={busy}>Отмена</button><button class="btn sm primary" onclick={add} disabled={busy || missing.length > 0}>Добавить</button></div>
  </div>
{/if}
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
              <td><button class="open" title="Открыть настройки сервера" onclick={() => (opened = s)}><b><ServerIcon size={13} /> {s.name}</b></button><div class="muted small mono cf-nowrap">{s.user ?? 'root'}@{s.ip}{s.port ? ':' + s.port : ''}</div></td>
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
                <button class="btn sm ghost" onclick={() => (opened = s)}><Settings2 size={13} /> настройки</button>
                <button class="btn sm ghost" class:active={panel?.uuid === s.uuid && panel.kind === 'domains'} onclick={() => show(s, 'domains')}><Globe size={13} /> адреса</button>
                <button class="btn sm ghost" class:active={panel?.uuid === s.uuid && panel.kind === 'resources'} onclick={() => show(s, 'resources')}><Boxes size={13} /> что на нём</button>
              </div></td>
            </tr>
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
{/if}

<style>
  .small {
    font-size: 12px;
  }
  .add {
    margin-bottom: 14px;
  }
  .open {
    text-align: left;
    color: inherit;
  }
  .open:hover b {
    color: var(--accent);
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
