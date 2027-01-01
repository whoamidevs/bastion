<script lang="ts">
  import type { desktop } from '../../wailsjs/go/models';
  import { app, type SecTab } from '../lib/state.svelte';
  import { api } from '../lib/events';
  import { glide } from '../lib/motion';
  import Checks from './security/Checks.svelte';
  import Logins from './security/Logins.svelte';
  import Bans from './security/Bans.svelte';
  import Exposure from './security/Exposure.svelte';
  import Users from './security/Users.svelte';
  import Scheduled from './security/Scheduled.svelte';
  import Drift from './security/Drift.svelte';
  import Compromise from './security/Compromise.svelte';
  import Encryption from './security/Encryption.svelte';
  import { ShieldCheck, LogIn, Ban, Globe, Users as UsersIcon, Clock, FileDiff, ScanSearch, Lock } from 'lucide-svelte';

  let { server }: { server: desktop.ServerView } = $props();

  const drift = $derived(app.drift[server.ID]?.length ?? 0);
  const subs: { id: SecTab; label: string; icon: any }[] = [
    { id: 'checks', label: 'Проверка', icon: ShieldCheck },
    { id: 'compromise', label: 'Признаки взлома', icon: ScanSearch },
    { id: 'encrypt', label: 'Шифрование', icon: Lock },
    { id: 'logins', label: 'Кто заходил', icon: LogIn },
    { id: 'bans', label: 'Блокировки', icon: Ban },
    { id: 'ports', label: 'Порты наружу', icon: Globe },
    { id: 'users', label: 'Пользователи и ключи', icon: UsersIcon },
    { id: 'scheduled', label: 'По расписанию', icon: Clock },
    { id: 'drift', label: 'Изменения настроек', icon: FileDiff },
  ];

  $effect(() => {
    if (server.state === 'online' && app.drift[server.ID] === undefined) {
      void api.DriftPaths(server.ID).then((p) => (app.drift[server.ID] = p ?? [])).catch(() => {});
    }
  });
</script>

<nav class="subnav" use:glide>
  {#each subs as s}
    <button class="sub" class:active={app.secTab === s.id} onclick={() => (app.secTab = s.id)}>
      <s.icon size={14} />
      {s.label}
      {#if s.id === 'drift' && drift > 0}<span class="count">{drift}</span>{/if}
      {#if s.id === 'encrypt' && app.vaultClosed[server.ID]}<span class="count">!</span>{/if}
    </button>
  {/each}
</nav>

{#if app.secTab === 'checks'}<Checks {server} />
{:else if app.secTab === 'compromise'}<Compromise {server} />
{:else if app.secTab === 'encrypt'}<Encryption {server} />
{:else if app.secTab === 'logins'}<Logins {server} />
{:else if app.secTab === 'bans'}<Bans {server} />
{:else if app.secTab === 'ports'}<Exposure {server} />
{:else if app.secTab === 'users'}<Users {server} />
{:else if app.secTab === 'scheduled'}<Scheduled {server} />
{:else if app.secTab === 'drift'}<Drift {server} />
{/if}

<style>
  .subnav {
    display: flex;
    gap: 4px;
    margin-bottom: 14px;
    overflow-x: auto;
    scrollbar-width: none;
    padding-bottom: 2px;
  }
  .sub {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    flex: none;
    padding: 6px 12px;
    border-radius: var(--radius-s);
    color: var(--text-3);
    font-weight: 500;
    font-size: 12.5px;
    border: 1px solid transparent;
    white-space: nowrap;
    transition: color 0.15s, background 0.15s;
  }
  .sub:hover {
    color: var(--text);
    background: var(--bg-hover);
  }
  .sub.active {
    color: var(--accent);
    background: none; /* drawn by the highlight that glides here */
  }
  .count {
    background: var(--rose);
    color: #fff;
    border-radius: 999px;
    font-size: 10.5px;
    font-weight: 700;
    padding: 0 6px;
    line-height: 16px;
  }
</style>
