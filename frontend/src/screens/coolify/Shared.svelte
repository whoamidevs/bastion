<script lang="ts">
  // Shared variables: pick whose they are, then the list.
  import { cf, listOf } from '../../lib/coolify';
  import { errText } from '../../lib/state.svelte';
  import SharedVars from './SharedVars.svelte';

  let { server }: { server: string } = $props();
  let scope = $state<'team' | 'project' | 'environment' | 'server'>('team');
  let projects = $state<any[]>([]);
  let servers = $state<any[]>([]);
  let envs = $state<any[]>([]);
  let project = $state('');
  let env = $state('');
  let srv = $state('');
  let err = $state('');

  $effect(() => {
    void server;
    Promise.all([cf(server, 'GET', '/projects'), cf(server, 'GET', '/servers')])
      .then(([p, s]) => {
        projects = listOf(p);
        servers = listOf(s);
        project = projects[0]?.uuid ?? '';
        srv = servers[0]?.uuid ?? '';
      })
      .catch((e) => (err = errText(e)));
  });
  $effect(() => {
    const p = project;
    env = '';
    if (!p) return;
    cf(server, 'GET', `/projects/${p}/environments`)
      .then((r) => {
        if (project !== p) return;
        envs = listOf(r, 'environments');
        env = envs[0]?.uuid ?? '';
      })
      .catch(() => (envs = []));
  });
  const path = $derived(scope === 'team' ? '/team/envs' : scope === 'server' ? (srv ? `/servers/${srv}/envs` : '') : scope === 'project' ? (project ? `/projects/${project}/envs` : '') : project && env ? `/projects/${project}/environments/${env}/envs` : '');
</script>

<div class="card">
  <div class="cf-bar">
    <span class="muted">Где действуют</span>
    <select aria-label="Где действуют" bind:value={scope}><option value="team">везде</option><option value="project">в проекте</option><option value="environment">в окружении проекта</option><option value="server">на сервере</option></select>
    {#if scope === 'project' || scope === 'environment'}<select aria-label="Проект" bind:value={project}>{#each projects as p}<option value={p.uuid}>{p.name}</option>{/each}</select>{/if}
    {#if scope === 'environment'}<select aria-label="Окружение" bind:value={env}>{#each envs as e}<option value={e.uuid}>{e.name}</option>{/each}</select>{/if}
    {#if scope === 'server'}<select aria-label="Сервер" bind:value={srv}>{#each servers as s}<option value={s.uuid}>{s.name}</option>{/each}</select>{/if}
  </div>
  {#if err}<p class="bad selectable">{err}</p>{:else if path}{#key path}<SharedVars {server} {path} {scope} />{/key}{:else}<p class="muted">Выбирать пока не из чего.</p>{/if}
</div>
