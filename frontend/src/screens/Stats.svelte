<script lang="ts">
  import type { desktop } from '../../wailsjs/go/models';
  import { app, live } from '../lib/state.svelte';
  import { bytes, rate, pct } from '../lib/format';
  import { noteLabel } from '../lib/format';
  import Waiting from '../components/Waiting.svelte';
  import Sparkline from '../components/Sparkline.svelte';
  import DiskSpace from '../components/DiskSpace.svelte';
  import ServerCleanup from '../components/ServerCleanup.svelte';

  let { server }: { server: desktop.ServerView } = $props();
  const snap = $derived(live.snapshots[server.ID]);
  const hist = $derived(live.history[server.ID]);
</script>

{#if !snap}
  <Waiting {server} />
{:else}
  <div class="fade-in disks"><DiskSpace serverID={server.ID} disks={(snap.Disks ?? []) as any} /></div>
  <div class="fade-in disks">{#key server.ID}<ServerCleanup serverID={server.ID} online={server.state === 'online'} docker={!!server.Env?.Docker} />{/key}</div>
  <div class="grid-2 stagger">
    <div class="col">
      <div class="card">
        <h3>CPU · {pct(snap.CPU?.Pct)}</h3>
        <Sparkline values={hist?.CPU ?? []} max={100} height={60} />
        <div class="cores">
          {#each snap.CPU?.PerCore ?? [] as c, i}
            <div class="core">
              <span class="muted mono">{i}</span>
              <div class="track"><div class="bar grow-in" style="transform:translateX({Math.min(100, c) - 100}%)"></div></div>
              <span class="mono">{c.toFixed(0)}%</span>
            </div>
          {/each}
        </div>
      </div>

      <div class="card">
        <h3>Память</h3>
        <div class="memline">
          <span style="width:{snap.Mem.UsedPct}%;background:var(--violet)" title="занято"></span>
          <span style="width:{(snap.Mem.Cached / snap.Mem.Total) * 100}%;background:var(--sky)" title="кэш"></span>
          <span style="width:{(snap.Mem.Buffers / snap.Mem.Total) * 100}%;background:var(--accent)" title="буферы"></span>
        </div>
        <div class="legend muted">
          <span><i style="background:var(--violet)"></i>used {bytes(snap.Mem.Used)}</span>
          <span><i style="background:var(--sky)"></i>cached {bytes(snap.Mem.Cached)}</span>
          <span><i style="background:var(--accent)"></i>buffers {bytes(snap.Mem.Buffers)}</span>
          <span>available {bytes(snap.Mem.Available)} / {bytes(snap.Mem.Total)}</span>
        </div>
        {#if snap.Mem.SwapTotal}<p class="muted" style="margin-top:8px">swap {bytes(snap.Mem.SwapUsed)} / {bytes(snap.Mem.SwapTotal)} ({pct(snap.Mem.SwapPct)})</p>{/if}
      </div>

      <div class="card">
        <h3>Сеть</h3>
        <table class="table compact">
          <thead><tr><th>Интерфейс</th><th>↓</th><th>↑</th><th>Всего</th><th>Ошибки</th></tr></thead>
          <tbody>
            {#each snap.Ifaces ?? [] as i}
              <tr>
                <td class="mono">{i.Name}</td>
                <td class="mono">{rate(i.RxRate)}</td>
                <td class="mono">{rate(i.TxRate)}</td>
                <td class="muted mono">{bytes(i.RxBytes)} / {bytes(i.TxBytes)}</td>
                <td class:warn={i.RxErr + i.TxErr + i.RxDrop + i.TxDrop > 0}>{i.RxErr + i.TxErr} err · {i.RxDrop + i.TxDrop} drop</td>
              </tr>
            {/each}
          </tbody>
        </table>
        <div class="row" style="margin-top:10px;gap:14px">
          <div class="grow"><span class="muted small">↓</span><Sparkline values={hist?.RxRate ?? []} color="var(--sky)" height={40} /></div>
          <div class="grow"><span class="muted small">↑</span><Sparkline values={hist?.TxRate ?? []} color="var(--mint)" height={40} /></div>
        </div>
      </div>
    </div>

    <div class="col">
      <div class="card">
        <h3>Самые прожорливые по процессору</h3>
        <table class="table compact">
          <thead><tr><th>PID</th><th>User</th><th>CPU%</th><th>MEM%</th><th>Команда</th></tr></thead>
          <tbody>
            {#each snap.TopCPU ?? [] as p}
              <tr><td class="mono muted">{p.PID}</td><td>{p.User}</td><td class="mono">{p.CPU.toFixed(1)}</td><td class="mono">{p.Mem.toFixed(1)}</td><td class="mono">{p.Cmd}</td></tr>
            {/each}
          </tbody>
        </table>
      </div>
      <div class="card">
        <h3>Самые прожорливые по памяти</h3>
        <table class="table compact">
          <thead><tr><th>PID</th><th>User</th><th>CPU%</th><th>MEM%</th><th>Команда</th></tr></thead>
          <tbody>
            {#each snap.TopMem ?? [] as p}
              <tr><td class="mono muted">{p.PID}</td><td>{p.User}</td><td class="mono">{p.CPU.toFixed(1)}</td><td class="mono">{p.Mem.toFixed(1)}</td><td class="mono">{p.Cmd}</td></tr>
            {/each}
          </tbody>
        </table>
      </div>
      <div class="card">
        <h3>Нагрузка (load average)</h3>
        <Sparkline values={hist?.Load1 ?? []} color="var(--amber)" height={60} />
        <p class="muted mono">{snap.Load?.map((l) => l.toFixed(2)).join(' · ')} при {snap.NCPU} CPU (норма — не выше числа CPU)</p>
      </div>
      {#if snap.Warnings?.length}
        <div class="card">
          <h3>Что не удалось собрать</h3>
          <ul class="muted small">{#each snap.Warnings as w}<li>{noteLabel(w)}</li>{/each}</ul>
        </div>
      {/if}
    </div>
  </div>
{/if}

<style>
  .disks {
    margin-bottom: 14px;
  }
  .col {
    display: flex;
    flex-direction: column;
    gap: 14px;
  }
  .col .card + .card {
    margin-top: 0;
  }
  .cores {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(180px, 1fr));
    gap: 6px 16px;
    margin-top: 12px;
  }
  .core {
    display: grid;
    grid-template-columns: 20px 1fr 42px;
    align-items: center;
    gap: 8px;
    font-size: 12px;
  }
  .track {
    height: 6px;
    border-radius: 999px;
    background: var(--bg-3);
    overflow: hidden;
  }
  .bar {
    height: 100%;
    background: var(--accent);
    border-radius: 999px;
    transition: transform 0.6s var(--ease);
  }
  .memline {
    display: flex;
    height: 12px;
    border-radius: 999px;
    overflow: hidden;
    background: var(--bg-3);
    contain: strict; /* its segments change width: keep that layout inside */
  }
  .memline span {
    display: block;
    transition: width 0.6s var(--ease);
  }
  .legend {
    display: flex;
    flex-wrap: wrap;
    gap: 14px;
    margin-top: 8px;
    font-size: 12px;
  }
  .legend i {
    display: inline-block;
    width: 8px;
    height: 8px;
    border-radius: 2px;
    margin-right: 5px;
  }
  .small {
    font-size: 12px;
  }
  ul {
    margin: 0;
    padding-left: 18px;
  }
</style>
