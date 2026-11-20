<script lang="ts">
  import type { desktop } from '../../../wailsjs/go/models';
  import { toast, errText, openPlaybook } from '../../lib/state.svelte';
  import { api } from '../../lib/events';
  import { createLoader } from '../../lib/load.svelte';
  import { when } from '../../lib/format';
  import Waiting from '../../components/Waiting.svelte';
  import SecHead from '../../components/SecHead.svelte';
  import { Unlock, ShieldPlus } from 'lucide-svelte';

  let { server }: { server: desktop.ServerView } = $props();
  const L = createLoader(() => api.Bans(server.ID));
  let manual = $state('');
  let busy = $state('');

  $effect(() => {
    if (server.state === 'online' && !L.st.data && !L.st.busy) void L.load();
  });
  const v = $derived(L.st.data);
  const banned = $derived((v?.jails ?? []).reduce((n, j) => n + (j.banned?.length ?? 0), 0));

  async function unban(jail: string, ip: string) {
    busy = jail + ip;
    try {
      await api.Unban(server.ID, jail, ip);
      toast('ok', `${ip} разблокирован`);
      await L.load();
    } catch (e) {
      toast('error', errText(e));
    } finally {
      busy = '';
    }
  }
  async function whitelist(ip: string) {
    busy = 'w' + ip;
    try {
      await api.WhitelistIP(server.ID, ip);
      toast('ok', `${ip} больше никогда не будет заблокирован`);
      await L.load();
    } catch (e) {
      toast('error', errText(e), 9000);
    } finally {
      busy = '';
    }
  }
  function jailTitle(n: string) {
    return n === 'sshd' ? 'SSH' : n === 'recidive' ? 'Повторные нарушители' : n;
  }
</script>

{#if server.state !== 'online'}
  <Waiting {server} text="Список блокировок читается у fail2ban на подключённом сервере." />
{:else}
  <div class="fade-in">
    <SecHead title="Кто заблокирован" sub="fail2ban на время блокирует адреса, с которых подбирают пароли. Если заблокировали вас (например, другой выходной узел Tor или коллегу), снимите блокировку здесь." busy={L.st.busy} at={v?.at as any} onrefresh={L.load} />
    {#if L.st.error}<p class="bad">{L.st.error}</p>{/if}
    {#if v && !v.installed}
      <div class="card">
        <p>fail2ban не установлен: адреса, которые подбирают пароли, никто не блокирует.</p>
        <button class="btn primary sm" style="margin-top:10px" onclick={() => openPlaybook('fail2ban')}><ShieldPlus size={14} /> Включить защиту от подбора паролей</button>
      </div>
    {:else if v && !v.running}
      <div class="card"><p class="bad">fail2ban установлен, но не отвечает.</p>{#if v.error}<p class="muted mono small">{v.error}</p>{/if}</div>
    {:else if v}
      <div class="card you">
        <div class="row" style="gap:18px;flex-wrap:wrap;align-items:center">
          <div><span class="muted small">Сервер видит вас как</span><div class="mono"><b>{v.seen_ip || '—'}</b>{#if v.via_tor} <span class="pill violet">выход Tor</span>{/if}</div></div>
          <div><span class="muted small">Заблокировано сейчас</span><div><b>{banned}</b></div></div>
          <div class="grow"></div>
          <div class="manual">
            <input class="mono" placeholder="адрес, например 203.0.113.7" bind:value={manual} onkeydown={(e) => e.key === 'Enter' && manual.trim() && unban('', manual.trim())} />
            <button class="btn sm" disabled={!manual.trim() || busy !== ''} onclick={() => unban('', manual.trim())}><Unlock size={13} /> Разблокировать</button>
          </div>
        </div>
        {#if v.via_tor}<p class="muted small" style="margin-top:8px">Через Tor ваш адрес время от времени меняется. Если сервер вас заблокировал, переподключитесь (Tor выберет другой выход) и снимите блокировку со старого адреса. Адреса Tor нельзя вносить в исключения: через них ходят тысячи людей.</p>{/if}
      </div>
      {#each v.jails as j}
        <div class="card">
          <div class="row" style="align-items:baseline;gap:10px;flex-wrap:wrap">
            <h3 style="margin:0">{jailTitle(j.name)}</h3>
            <span class="muted small">заблокировано сейчас {j.banned.length} · всего {j.total_banned} · неудачных попыток сейчас {j.failed}{#if j.ban_time} · блокировка на {j.ban_time}{/if}</span>
          </div>
          {#if j.banned.length}
            <table class="table compact" style="margin-top:8px">
              <thead><tr><th>Адрес</th><th>Заблокирован до</th><th></th><th></th></tr></thead>
              <tbody>
                {#each j.banned as b}
                  <tr class:me={b.you}>
                    <td class="mono"><b>{b.ip}</b></td>
                    <td class="muted">{b.until ? when(b.until as any) : '—'}</td>
                    <td>{#if b.you === 'seen'}<span class="pill rose">это вы сейчас</span>{:else if b.you === 'real'}<span class="pill rose">ваш настоящий адрес</span>{/if}</td>
                    <td class="acts">
                      <button class="btn sm" disabled={busy !== ''} onclick={() => unban(j.name, b.ip)}><Unlock size={13} /> Разблокировать</button>
                      <button class="btn sm ghost" disabled={busy !== '' || (v.via_tor && b.ip === v.seen_ip)} title={v.via_tor && b.ip === v.seen_ip ? 'Это выход Tor — его нельзя вносить в исключения' : 'Никогда не блокировать этот адрес'} onclick={() => whitelist(b.ip)}>В исключения</button>
                    </td>
                  </tr>
                {/each}
              </tbody>
            </table>
          {:else}
            <p class="ok small" style="margin-top:8px">Сейчас никто не заблокирован.</p>
          {/if}
          {#if j.ignore.length}
            <p class="muted small" style="margin-top:8px">Никогда не блокируются: <span class="mono">{j.ignore.join(', ')}</span></p>
          {/if}
        </div>
      {/each}
    {:else if L.st.busy}
      <div class="empty"><div class="pulse muted">Спрашиваю fail2ban…</div></div>
    {/if}
  </div>
{/if}

<style>
  .small {
    font-size: 12px;
  }
  .manual {
    display: flex;
    gap: 6px;
  }
  .manual input {
    width: 220px;
  }
  tr.me td {
    background: var(--rose-bg);
  }
  .acts {
    text-align: right;
    white-space: nowrap;
  }
  .acts .btn + .btn {
    margin-left: 4px;
  }
</style>
