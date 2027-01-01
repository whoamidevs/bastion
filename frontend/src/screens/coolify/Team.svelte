<script lang="ts">
  import { glide } from '../../lib/motion';
  import { cf, listOf, query, when } from '../../lib/coolify';
  import { errText } from '../../lib/state.svelte';
  import Entities from './Entities.svelte';
  import { Users, Tags, History, Rocket, RefreshCw } from 'lucide-svelte';

  let { server }: { server: string } = $props();
  let tab = $state<'audit' | 'tags' | 'members'>('audit');
  let page = $state(1);
  let search = $state('');
  let asked = $state('');
  let log = $state<{ rows: any[]; last: number } | null>(null);
  let err = $state('');
  let busy = $state(false);

  async function load() {
    busy = true;
    try {
      const r = await cf<any>(server, 'GET', '/audit-events' + query({ per_page: 50, page, search: asked }));
      log = { rows: listOf(r), last: r?.last_page ?? 1 };
      err = '';
    } catch (e) {
      err = errText(e);
    } finally {
      busy = false;
    }
  }
  $effect(() => {
    void page;
    void asked;
    if (tab === 'audit') void load();
  });
</script>

<nav class="cf-subnav" use:glide>
  <button class="cf-sub" class:active={tab === 'audit'} onclick={() => (tab = 'audit')}><History size={14} /> Журнал Coolify</button>
  <button class="cf-sub" class:active={tab === 'tags'} onclick={() => (tab = 'tags')}><Tags size={14} /> Метки</button>
  <button class="cf-sub" class:active={tab === 'members'} onclick={() => (tab = 'members')}><Users size={14} /> Участники</button>
</nav>
<div class="card">
  {#if tab === 'audit'}
    <div class="cf-bar">
      <input type="text" placeholder="найти в журнале" bind:value={search} onkeydown={(e) => e.key === 'Enter' && ((page = 1), (asked = search.trim()))} />
      <span class="muted">Кто и что менял в Coolify: через панель и через API.</span>
      <span class="grow"></span>
      <button class="btn sm ghost icon" title="Обновить" onclick={load} disabled={busy}><RefreshCw size={13} class={busy ? 'spin' : ''} /></button>
    </div>
    {#if err}<p class="bad selectable" style="white-space:pre-wrap">{err}</p>
    {:else if !log}<div class="cf-spin"></div>
    {:else if log.rows.length === 0}<p class="muted">Записей нет.</p>
    {:else}
      <div class="table-wrap"><table class="table compact">
        <thead><tr><th>Когда</th><th>Кто</th><th>Что</th><th>Откуда</th></tr></thead>
        <tbody>{#each log.rows as r (r.id)}<tr><td class="cf-nowrap">{when(r.created_at)}</td><td>{r.actor_name ?? ''}</td><td>{r.description || r.event}{#if r.resource_name}<div class="muted small">{r.resource_name}</div>{/if}</td><td class="muted">{r.source === 'api' ? 'API' : r.source === 'ui' ? 'панель' : (r.source ?? '')}</td></tr>{/each}</tbody>
      </table></div>
      {#if log.last > 1}<div class="cf-bar" style="margin:10px 0 0"><button class="btn sm" onclick={() => page--} disabled={page <= 1 || busy}>новее</button><span class="muted">{page} из {log.last}</span><button class="btn sm" onclick={() => page++} disabled={page >= log.last || busy}>старее</button></div>{/if}
    {/if}
  {:else if tab === 'tags'}
    <Entities {server} path="/tags" about="Метка объединяет приложения, чтобы деплоить их разом. Ставится у самого приложения, на вкладке «Ещё»." addLabel="метка" fields={() => [{ fields: [{ key: 'name', label: 'Название', required: true }] }]}
      deleteText={(t) => `Удалить метку «${t.name}»? Приложения останутся.`}
      extras={[{ label: 'деплой всех', icon: Rocket, confirm: (t) => `Запустить деплой всего, что помечено «${t.name}»?`, run: async (t) => (await cf(server, 'POST', '/deploy' + query({ tag: t.name })), `Деплой по метке «${t.name}» поставлен в очередь.`) }]} />
  {:else}
    {#await Promise.all([cf(server, 'GET', '/teams/current'), cf(server, 'GET', '/teams/current/members')])}<div class="cf-spin"></div>
    {:then [team, members]}
      <p class="muted" style="margin-top:0">Команда «{team?.name}». Пригласить человека или сменить его роль можно в панели Coolify: через API этого сделать нельзя.</p>
      <table class="table compact"><tbody>{#each listOf(members, 'members') as m (m.id)}<tr><td><b>{m.name}</b></td><td class="mono selectable">{m.email}</td><td>{#if m.two_factor_confirmed_at}<span class="pill mint">вход с кодом</span>{:else if 'two_factor_confirmed_at' in m}<span class="pill amber">вход только по паролю</span>{/if}</td></tr>{/each}</tbody></table>
    {:catch e}<p class="bad selectable" style="white-space:pre-wrap">{errText(e)}</p>{/await}
  {/if}
</div>

<style>
  .small {
    font-size: 12px;
  }
  input {
    font-size: 12.5px;
    width: 220px;
  }
</style>
