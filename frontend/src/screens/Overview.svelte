<script lang="ts">
  import { keychainFrom } from '../lib/platform';
  import type { desktop } from '../../wailsjs/go/models';
  import { app, live, toast, errText } from '../lib/state.svelte';
  import { api } from '../lib/events';
  import { bytes, rate, durNs, pct, scoreClass, time, ago } from '../lib/format';
  import Meter from '../components/Meter.svelte';
  import Sparkline from '../components/Sparkline.svelte';
  import ScoreRing from '../components/ScoreRing.svelte';
  import Waiting from '../components/Waiting.svelte';
  import RouteCard from '../components/RouteCard.svelte';
  import QuickActions from '../components/QuickActions.svelte';
  import { openSecurity } from '../lib/state.svelte';
  import { authLabel } from '../lib/format';

  let { server }: { server: desktop.ServerView } = $props();
  const snap = $derived(live.snapshots[server.ID]);
  const hist = $derived(live.history[server.ID]);
  const env = $derived(server.Env);
  const rx = $derived((snap?.Ifaces ?? []).reduce((a, i) => a + (i.RxRate ?? 0), 0));
  const tx = $derived((snap?.Ifaces ?? []).reduce((a, i) => a + (i.TxRate ?? 0), 0));
  const f2b = $derived((snap as any)?.Fail2ban);
  const sshFailed = $derived((snap as any)?.SSHFailed24h ?? 0);

  async function forgetPasswords() {
    try {
      await api.ForgetPasswords(server.ID);
      toast('ok', `Сохранённый пароль удалён ${keychainFrom}`);
    } catch (e) {
      toast('error', errText(e));
    }
  }
</script>

{#if !snap}
  <Waiting {server} />
{:else}
  {#if app.vaultClosed[server.ID]}
    <button class="drift shut fade-in" onclick={() => openSecurity('encrypt')}>
      <b>Зашифрованное хранилище закрыто</b>
      <span class="muted">Сайты, которые в нём лежат, не работают.</span>
      <span class="accent">Ввести пароль →</span>
    </button>
  {/if}
  {#if app.drift[server.ID]?.length}
    <button class="drift fade-in" onclick={() => openSecurity('drift')}>
      <b>Важные настройки изменены не через Bastion Terminal</b>
      <span class="muted">({app.drift[server.ID].length} {app.drift[server.ID].length === 1 ? 'файл' : 'файла(ов)'}: {app.drift[server.ID].slice(0, 3).join(', ')}{app.drift[server.ID].length > 3 ? '…' : ''})</span>
      <span class="accent">Посмотреть, что изменилось →</span>
    </button>
  {/if}
  <RouteCard {server} />
  <div class="grid stagger" style="margin-top:14px">
    <div class="card host">
      <div class="row">
        <div class="grow">
          <h2 class="mono">{snap.Hostname}</h2>
          <p class="muted">{env?.PrettyName ?? ''} {env?.Arch ? `· ${env.Arch}` : ''} · {snap.Kernel}</p>
        </div>
        <div class="facts">
          <div><span class="muted">работает</span><b>{durNs(snap.Uptime)}</b></div>
          <div><span class="muted">нагрузка 1/5/15 мин</span><b class="mono">{snap.Load?.map((l) => l.toFixed(2)).join(' ')}</b></div>
          <div><span class="muted">процессоров</span><b>{snap.NCPU}</b></div>
          <div><span class="muted">часовой пояс</span><b>{snap.TZ || '—'}</b></div>
        </div>
      </div>
      <div class="meters">
        <Meter label="Процессор" value={snap.CPU?.Pct} detail={`${snap.NCPU} CPU`} />
        <Meter label="Память" value={snap.Mem?.UsedPct} detail={`${bytes(snap.Mem?.Used)} / ${bytes(snap.Mem?.Total)}`} color="var(--violet)" />
        {#if snap.Mem?.SwapTotal}
          <Meter label="Swap" value={snap.Mem.SwapPct} detail={`${bytes(snap.Mem.SwapUsed)} / ${bytes(snap.Mem.SwapTotal)}`} color="var(--sky)" />
        {/if}
        {#each (snap.Disks ?? []).slice(0, 3) as d}
          <Meter label={d.Mount === '/' ? 'Диск' : d.Mount} value={d.UsePct} detail={`свободно ${bytes(d.Avail)} из ${bytes(d.Size)}`} color={d.UsePct >= 90 ? 'var(--rose)' : d.UsePct >= 75 ? 'var(--amber)' : 'var(--sky)'} />
        {/each}
      </div>
    </div>

    <div class="card charts">
      <h3>Последние {Math.max(1, Math.round(((hist?.CPU?.length ?? 0) * ((app.info?.settings.PollInterval ?? 5e9) / 1e9)) / 60))} мин</h3>
      <div class="chart"><span class="lbl">CPU</span><Sparkline values={hist?.CPU ?? []} max={100} /><span class="val mono">{pct(snap.CPU?.Pct)}</span></div>
      <div class="chart"><span class="lbl">RAM</span><Sparkline values={hist?.Mem ?? []} max={100} color="var(--violet)" /><span class="val mono">{pct(snap.Mem?.UsedPct)}</span></div>
      <div class="chart"><span class="lbl">↓</span><Sparkline values={hist?.RxRate ?? []} color="var(--sky)" /><span class="val mono">{rate(rx)}</span></div>
      <div class="chart"><span class="lbl">↑</span><Sparkline values={hist?.TxRate ?? []} color="var(--mint)" /><span class="val mono">{rate(tx)}</span></div>
      <div class="chart"><span class="lbl">нагр.</span><Sparkline values={hist?.Load1 ?? []} color="var(--amber)" /><span class="val mono">{snap.Load?.[0]?.toFixed(2)}</span></div>
      <p class="muted small">открытых соединений: {snap.Conns} · обновлено {time(snap.Time)}</p>
    </div>

    <div class="col2">
    <QuickActions {server} />
    <div class="card state">
      <h3>Состояние</h3>
      <dl class="kv">
        <dt>Оценка безопасности</dt>
        <dd>
          {#if server.score}
            <span class="score {scoreClass(server.score.total)}">{server.score.total}</span>
            <span class="muted">пройдено {server.score.passed} · провалено {server.score.failed} · предупреждений {server.score.warned}</span>
            <button class="btn ghost sm" onclick={() => (app.tab = 'security')}>подробнее</button>
          {:else}
            <button class="btn sm" onclick={() => (app.tab = 'security')}>Проверить</button>
          {/if}
        </dd>
        <dt>Вход</dt>
        <dd>
          {authLabel(server.auth_method)} <span class="muted mono small" title="отпечаток ключа сервера">{server.fingerprint ?? ''}</span>
          {#if server.SavedSecrets?.length}
            <span class="muted">· пароль сохранён на этом компьютере</span>
            <button class="btn ghost sm" onclick={forgetPasswords}>забыть</button>
          {/if}
        </dd>
        <dt>Обновления</dt>
        <dd>
          {#if snap.Updates?.Total}{snap.Updates.Total} ожидают{#if snap.Updates?.Security > 0}, <span class="warn">из них {snap.Updates.Security} по безопасности</span>{/if}{:else}<span class="ok">всё установлено</span>{/if}
          {#if snap.RebootRequired} <span class="pill amber">нужна перезагрузка</span>{/if}
        </dd>
        <dt>Сервисы</dt>
        <dd>
          {#if snap.FailedUnits?.length}<span class="bad">упало: {snap.FailedUnits.length}</span>{:else}<span class="ok">все работают</span>{/if}
          <span class="muted">· открытых портов: {snap.Listening?.length ?? 0}{#if snap.Containers?.length} · контейнеров: {snap.Containers.length}{/if}</span>
        </dd>
        <dt>Защита от подбора</dt>
        <dd>{#if f2b?.Available}fail2ban работает: забанено сейчас {f2b.Banned}, всего {f2b.TotalBanned} <button class="btn ghost sm" onclick={() => openSecurity('bans')}>кто</button>{:else}<span class="muted">fail2ban не установлен</span>{/if}</dd>
        <dt>Попытки взлома</dt>
        <dd class:warn={sshFailed > 50}>{sshFailed} неудачных входов по SSH за сутки</dd>
        {#if snap.TempC != null}<dt>Температура</dt><dd>{snap.TempC.toFixed(0)} °C</dd>{/if}
        {#if env}
          <dt>На сервере есть</dt>
          <dd class="muted">{[env.PkgManager, env.Init, env.Firewall !== 'none' ? env.Firewall : null, env.Fail2ban ? 'fail2ban' : null, env.Docker ? 'docker' : null, env.IsRoot ? 'root' : env.Sudo ? 'sudo ✓' : 'sudo ✗'].filter(Boolean).join(' · ')}</dd>
        {/if}
      </dl>
    </div>
    </div>

    <div class="card">
      <div class="row" style="justify-content:space-between;align-items:baseline"><h3>Кто входил на сервер</h3><button class="btn ghost sm" onclick={() => openSecurity('logins')}>все входы →</button></div>
      <table class="table compact">
        <tbody>
          {#each (snap.Logins ?? []).slice(0, 8) as l}
            <tr>
              <td><b>{l.User}</b></td>
              <td class="mono muted">{l.From || l.TTY}</td>
              <td class="muted">{l.When}</td>
              <td>{#if l.Still}<span class="pill mint">в системе</span>{/if}</td>
            </tr>
          {:else}
            <tr><td class="muted">данных о входах нет</td></tr>
          {/each}
        </tbody>
      </table>
      {#if server.score}
        <div class="ringwrap"><ScoreRing score={server.score.total} size={120} sub={server.score.total >= 80 ? 'хорошо' : server.score.total >= 50 ? 'требует внимания' : 'критично'} /></div>
      {/if}
    </div>
  </div>
  {#if app.snapErrors[server.ID]}
    <p class="warn small" style="margin-top:12px">▲ Последний сбор данных не удался: {app.snapErrors[server.ID]}</p>
  {/if}
{/if}

<style>
  .grid {
    display: grid;
    grid-template-columns: 3fr 2fr;
    gap: 14px;
  }
  .card + .card {
    margin-top: 0;
  }
  .col2 {
    display: flex;
    flex-direction: column;
    gap: 14px;
    min-width: 0;
  }
  .drift {
    display: flex;
    gap: 8px;
    flex-wrap: wrap;
    align-items: baseline;
    width: 100%;
    text-align: left;
    padding: 10px 14px;
    margin-bottom: 14px;
    border: 1px solid var(--rose);
    border-radius: var(--radius);
    background: var(--rose-bg);
    color: var(--text);
  }
  .drift b {
    color: var(--rose);
  }
  .host h2 {
    font-size: 18px;
    overflow-wrap: anywhere;
  }
  .facts {
    display: flex;
    gap: 18px;
  }
  .facts div {
    display: flex;
    flex-direction: column;
    font-size: 12px;
  }
  .facts b {
    font-size: 13px;
  }
  .meters {
    display: flex;
    flex-direction: column;
    gap: 12px;
    margin-top: 16px;
  }
  .charts .chart {
    display: grid;
    grid-template-columns: 36px 1fr 70px;
    align-items: center;
    gap: 10px;
    margin-bottom: 4px;
  }
  .lbl {
    color: var(--text-3);
    font-size: 12px;
  }
  .val {
    text-align: right;
    font-size: 12px;
    color: var(--text-2);
  }
  .small {
    font-size: 12px;
    margin-top: 8px;
  }
  .score {
    font-weight: 700;
    font-family: var(--font-mono);
    padding: 1px 8px;
    border-radius: 6px;
    margin-right: 8px;
  }
  .score.mint {
    background: var(--mint-bg);
    color: var(--mint);
  }
  .score.amber {
    background: var(--amber-bg);
    color: var(--amber);
  }
  .score.rose {
    background: var(--rose-bg);
    color: var(--rose);
  }
  .ringwrap {
    display: flex;
    justify-content: center;
    margin-top: 12px;
  }
  @media (max-width: 1100px) {
    .grid {
      grid-template-columns: 1fr;
    }
  }
</style>
