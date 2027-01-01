<script lang="ts">
  import type { desktop } from '../../../wailsjs/go/models';
  import { toast, errText, openSecurity } from '../../lib/state.svelte';
  import { api } from '../../lib/events';
  import { createLoader } from '../../lib/load.svelte';
  import { when } from '../../lib/format';
  import Flag from '../../components/Flag.svelte';
  import Waiting from '../../components/Waiting.svelte';
  import SecHead from '../../components/SecHead.svelte';
  import { Globe } from 'lucide-svelte';

  let { server }: { server: desktop.ServerView } = $props();
  const L = createLoader(() => api.Logins(server.ID));
  let only = $state<'all' | 'other'>('all');
  let countries = $state<Record<string, string>>({});
  let geoBusy = $state(false);

  $effect(() => {
    L.auto(server.state === 'online');
  });

  const v = $derived(L.st.data);
  const rows = $derived((v?.events ?? []).filter((e) => only === 'all' || e.origin === 'other'));
  const maxFailed = $derived(Math.max(1, ...(v?.failed ?? []).map((f) => f.count)));

  async function lookup() {
    geoBusy = true;
    try {
      const ips = [...new Set([...(v?.events ?? []).map((e) => e.ip), ...(v?.failed ?? []).map((f) => f.ip)])];
      countries = { ...countries, ...((await api.LoginCountries(server.ID, ips)) ?? {}) };
    } catch (e) {
      toast('error', errText(e));
    } finally {
      geoBusy = false;
    }
  }

  function method(e: desktop.LoginEvent): string {
    switch (e.method) {
      case 'key':
        return 'ключ';
      case 'password':
        return 'пароль';
      case 'code':
        return 'код';
      case 'key+code':
        return 'ключ + код';
      case 'key+password':
        return 'ключ + пароль';
    }
    return e.method_raw;
  }
  const origin: Record<string, { cls: string; label: string; hint: string }> = {
    bastion: { cls: 'mint', label: 'Bastion Terminal', hint: 'Это подключение открыл Bastion Terminal на этом компьютере' },
    yours: { cls: 'sky', label: 'ваш ключ', hint: 'Вход ключом, который лежит на этом компьютере, но не через Bastion Terminal (например, из терминала)' },
    other: { cls: 'rose', label: 'не из Bastion Terminal', hint: 'Bastion Terminal не открывал это подключение, и ключ не с этого компьютера. Если это не вы и не ваши коллеги — сервер мог быть взломан' },
    unknown: { cls: 'dim', label: 'до учёта', hint: 'Этот вход был раньше, чем Bastion Terminal начал запоминать свои подключения' },
  };
</script>

{#if server.state !== 'online'}
  <Waiting {server} text="Список входов читается из журнала SSH на подключённом сервере." />
{:else}
  <div class="fade-in">
    <SecHead title="Кто заходил за 30 дней" sub="Успешные входы по SSH из журнала сервера. Bastion Terminal помнит свои подключения и подсвечивает остальные — так видно, если на сервер заходил кто-то ещё." busy={L.st.busy} at={v?.at as any} onrefresh={L.load}>
      {#if v?.events?.length}
        <button class="btn sm ghost" onclick={lookup} disabled={geoBusy} title="Адреса отправятся сервису country.is — через Tor, если сервер подключён через Tor. Больше ничего не передаётся."><Globe size={13} class={geoBusy ? 'spin' : ''} /> Показать страны</button>
      {/if}
    </SecHead>
    {#if L.st.error}<p class="bad">{L.st.error}</p>{/if}
    {#if v}
      <div class="layout">
        <div class="card main">
          <div class="chips">
            <button class="chip" class:active={only === 'all'} onclick={() => (only = 'all')}>Все · {v.events.length}</button>
            <button class="chip" class:active={only === 'other'} class:alarm={v.others > 0} onclick={() => (only = 'other')}>Не из Bastion Terminal · {v.others}</button>
            {#if v.tracked_from}<span class="muted small" style="margin-left:auto">Bastion Terminal отмечает свои входы с {when(v.tracked_from as any)}</span>{/if}
          </div>
          {#if !v.source}
            <p class="muted">Журнал входов SSH не найден (нет journald и /var/log/auth.log) или для чтения нужны права root.</p>
          {:else if rows.length === 0}
            <p class="ok" style="margin-top:10px">{only === 'other' ? '✔ Все входы — ваши.' : 'За 30 дней входов не было.'}</p>
          {:else}
            <table class="table compact">
              <thead><tr><th>Когда</th><th>Пользователь</th><th>Откуда</th><th>Как вошёл</th><th>Кто</th></tr></thead>
              <tbody>
                {#each rows as e}
                  {@const o = origin[e.origin]}
                  <tr class:alarm={e.origin === 'other'}>
                    <td class="nowrap">{when(e.at as any)}</td>
                    <td><b>{e.user}</b></td>
                    <td class="mono nowrap">{#if countries[e.ip]}<Flag cc={countries[e.ip]} /> {/if}{e.ip}{#if e.local}<span class="muted"> · локальный</span>{/if}</td>
                    <td>{method(e)}{#if e.key_name}<div class="muted small">«{e.key_name}»</div>{:else if e.key_fp}<div class="muted mono small" title={e.key_fp}>{e.key_fp.slice(7, 19)}…</div>{/if}</td>
                    <td><span class="pill {o.cls}" title={o.hint}>{o.label}</span></td>
                  </tr>
                {/each}
              </tbody>
            </table>
          {/if}
        </div>
        <aside class="card">
          <h3>Пытались подобрать пароль</h3>
          <p class="muted small">За последние сутки: <b class:warn={v.failed_total > 50}>{v.failed_total}</b> неудачных попыток.</p>
          {#if v.failed.length}
            <div class="fails">
              {#each v.failed as f}
                <div class="fail">
                  <span class="mono">{#if countries[f.ip]}<Flag cc={countries[f.ip]} /> {/if}{f.ip}</span>
                  <div class="track"><div class="bar" style="width:{(f.count / maxFailed) * 100}%"></div></div>
                  <span class="mono muted">{f.count}</span>
                </div>
              {/each}
            </div>
            <button class="btn sm" style="margin-top:12px" onclick={() => openSecurity('bans')}>Кто заблокирован</button>
          {:else}
            <p class="ok small" style="margin-top:8px">Попыток не было.</p>
          {/if}
        </aside>
      </div>
    {:else if L.st.busy}
      <div class="empty"><div class="pulse muted">Читаю журнал входов…</div></div>
    {/if}
  </div>
{/if}

<style>
  .layout {
    display: grid;
    grid-template-columns: minmax(0, 1fr) 300px;
    gap: 14px;
    align-items: start;
  }
  @media (max-width: 1100px) {
    .layout {
      grid-template-columns: minmax(0, 1fr);
    }
  }
  .card + .card {
    margin-top: 0;
  }
  .main {
    overflow-x: auto;
  }
  .chips {
    display: flex;
    gap: 6px;
    align-items: center;
    margin-bottom: 8px;
    flex-wrap: wrap;
  }
  .chip {
    padding: 4px 10px;
    border-radius: 999px;
    border: 1px solid var(--border);
    color: var(--text-3);
    font-size: 12px;
  }
  .chip.active {
    background: var(--accent-bg);
    color: var(--accent);
    border-color: transparent;
  }
  .chip.alarm {
    color: var(--rose);
  }
  tr.alarm td {
    background: var(--rose-bg);
  }
  .nowrap {
    white-space: nowrap;
  }
  .small {
    font-size: 12px;
  }
  .fails {
    display: flex;
    flex-direction: column;
    gap: 6px;
    margin-top: 10px;
    font-size: 12px;
  }
  .fail {
    display: grid;
    grid-template-columns: 130px 1fr 40px;
    gap: 8px;
    align-items: center;
  }
  .fail .mono:first-child {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .track {
    height: 6px;
    border-radius: 999px;
    background: var(--bg-3);
    overflow: hidden;
  }
  .bar {
    height: 100%;
    background: var(--amber);
    border-radius: 999px;
  }
  .fail span:last-child {
    text-align: right;
  }
</style>
