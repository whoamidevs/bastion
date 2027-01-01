<script lang="ts">
  import type { desktop } from '../../wailsjs/go/models';
  import { app, live, openSecurity } from '../lib/state.svelte';
  import Waiting from '../components/Waiting.svelte';
  import IssueModal from '../components/IssueModal.svelte';
  import { ScrollText, MessageSquareText } from 'lucide-svelte';

  let { server }: { server: desktop.ServerView } = $props();
  const snap = $derived(live.snapshots[server.ID]);
  const ports = $derived([...(snap?.Listening ?? [])].sort((a, b) => a.Port - b.Port));
  const f2b = $derived((snap as any)?.Fail2ban);
  let issueUnit = $state<string | null>(null);
  function logsOf(u: string) {
    try {
      sessionStorage.setItem('bastion.logs.unit', u);
    } catch {
      /* no storage */
    }
    app.tab = 'logs';
  }
  function isPublic(addr: string) {
    return addr.startsWith('0.0.0.0') || addr.startsWith('*') || addr.startsWith('::') || addr.startsWith('[::]');
  }
</script>

{#if !snap}
  <Waiting {server} />
{:else}
  <div class="grid-2 fade-in">
    <div class="col">
      <div class="card">
        <div class="row" style="justify-content:space-between;align-items:baseline"><h3>Открытые порты</h3><button class="btn ghost sm" onclick={() => openSecurity('ports')}>что видно из интернета →</button></div>
        <table class="table compact">
          <thead><tr><th>Proto</th><th>Порт</th><th>Адрес</th><th>Видимость</th><th>Процесс</th></tr></thead>
          <tbody>
            {#each ports as p}
              <tr>
                <td class="muted">{p.Proto}</td>
                <td class="mono"><b>{p.Port}</b></td>
                <td class="mono muted">{p.Addr}</td>
                <td>{#if isPublic(p.Addr)}<span class="pill amber">public</span>{:else}<span class="pill dim">local</span>{/if}</td>
                <td class="mono accent">{p.Process}{#if p.PID}<span class="muted"> · {p.PID}</span>{/if}</td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
      <div class="card">
        <div class="row" style="justify-content:space-between;align-items:center">
          <h3 style="margin:0">Docker</h3>
          {#if server.Env?.Docker}<button class="btn sm" onclick={() => (app.tab = 'docker')}>Управлять</button>{/if}
        </div>
        {#if snap.Containers?.length}
          <table class="table compact" style="margin-top:8px">
            <tbody>
              {#each snap.Containers as c}
                <tr><td><span class="ok">▪</span> <b>{c.Name}</b></td><td class="mono muted">{c.Image}</td><td class="muted">{c.Status}</td></tr>
              {/each}
            </tbody>
          </table>
        {:else if server.Env?.Docker}
          <p class="muted" style="margin-top:8px">Docker установлен и работает, запущенных контейнеров нет. Остановленные контейнеры, образы и управление — во вкладке «Docker».</p>
        {:else}
          <p class="muted" style="margin-top:8px">Docker не установлен. Поставить его можно во вкладке «Плагины».</p>
        {/if}
      </div>
    </div>
    <div class="col">
      <div class="card">
        <h3>Упавшие сервисы</h3>
        {#if snap.FailedUnits?.length}
          {#each snap.FailedUnits as u}
            <div class="unit">
              <span class="bad">✖</span>
              <div class="grow"><b class="mono">{u.Name}</b><div class="muted small">{u.Desc} · {u.Load}/{u.Active}/{u.Sub}</div></div>
              <button class="btn sm ghost" onclick={() => logsOf(u.Name)} title="Открыть лог этого сервиса"><ScrollText size={13} /> Лог</button>
              <button class="btn sm ghost" onclick={() => (issueUnit = u.Name)} title="Собрать описание проблемы для вопроса"><MessageSquareText size={13} /> Для вопроса</button>
            </div>
          {/each}
        {:else}
          <p class="ok">✔ Все сервисы работают</p>
        {/if}
      </div>
      <div class="card">
        <h3>Защита от подбора пароля (fail2ban)</h3>
        {#if f2b?.Available}
          <p>Забанено сейчас <b>{f2b.Banned}</b> · всего <b>{f2b.TotalBanned}</b> · неудачных попыток {f2b.Failed}</p>
          {#if f2b.IPs?.length}
            <div class="ips mono muted">{#each f2b.IPs.slice(0, 30) as ip}<span>{ip}</span>{/each}</div>
          {/if}
        {:else}
          <p class="muted">fail2ban не установлен (или для его просмотра нужны права root).</p>
        {/if}
      </div>
      <div class="card">
        <h3>Кто сейчас на сервере</h3>
        <table class="table compact">
          <tbody>
            {#each snap.Sessions ?? [] as s}
              <tr><td><b>{s.User}</b></td><td class="mono muted">{s.TTY}</td><td class="mono">{s.From}</td><td class="muted">{s.Since}</td></tr>
            {:else}
              <tr><td class="muted">никого, кроме этого подключения</td></tr>
            {/each}
          </tbody>
        </table>
      </div>
    </div>
  </div>
{/if}
{#if issueUnit}<IssueModal serverId={server.ID} unit={issueUnit} onclose={() => (issueUnit = null)} />{/if}

<style>
  .col {
    display: flex;
    flex-direction: column;
    gap: 14px;
  }
  .col .card + .card {
    margin-top: 0;
  }
  .unit {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 6px 0;
    border-bottom: 1px solid var(--border);
  }
  .unit:last-child {
    border-bottom: 0;
  }
  .small {
    font-size: 12px;
  }
  .ips {
    display: flex;
    flex-wrap: wrap;
    gap: 6px 12px;
    margin-top: 8px;
    font-size: 12px;
  }
</style>
