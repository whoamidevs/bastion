<script lang="ts">
  import { cf, listOf, when, bytes } from '../../lib/coolify';
  import { toast, errText } from '../../lib/state.svelte';
  import { Plus, RefreshCw, Trash2, Play, History } from 'lucide-svelte';

  let { server, uuid }: { server: string; uuid: string } = $props();

  type Plan = { uuid: string; frequency?: string; enabled?: boolean; save_s3?: boolean; databases_to_backup?: string | null };
  type Run = { uuid: string; filename?: string; size?: number; created_at?: string; status?: string; message?: string | null };
  let plans = $state<Plan[] | null>(null);
  let err = $state('');
  let busy = $state(false);
  let adding = $state(false);
  let freq = $state('daily');
  let custom = $state('0 3 * * *');
  let now = $state(true);
  let runsFor = $state('');
  let runs = $state<Run[] | null>(null);
  let removing = $state('');

  const freqs: [string, string][] = [['hourly', 'каждый час'], ['daily', 'каждый день'], ['weekly', 'каждую неделю'], ['monthly', 'каждый месяц'], ['custom', 'своё расписание (cron)']];
  const freqLabel = (f?: string) => freqs.find(([v]) => v === f)?.[1] ?? f ?? '';
  const base = $derived(`/databases/${uuid}/backups`);

  async function load() {
    busy = true;
    try {
      plans = listOf(await cf(server, 'GET', base), 'backups');
      err = '';
    } catch (e) {
      err = errText(e);
    } finally {
      busy = false;
    }
  }
  $effect(() => {
    void uuid;
    void load();
  });

  async function act(what: string, fn: () => Promise<unknown>) {
    busy = true;
    try {
      await fn();
      toast('ok', what);
      adding = false;
      removing = '';
      await load();
    } catch (e) {
      toast('error', errText(e), 10000);
    } finally {
      busy = false;
    }
  }
  const add = () => act('Расписание копий создано.', () => cf(server, 'POST', base, { frequency: freq === 'custom' ? custom.trim() : freq, enabled: true, backup_now: now }));
  const toggle = (p: Plan) => act(p.enabled ? 'Расписание выключено.' : 'Расписание включено.', () => cf(server, 'PATCH', `${base}/${p.uuid}`, { enabled: !p.enabled }));
  const runNow = (p: Plan) => act('Копия поставлена в очередь. Она появится в списке через минуту-другую.', () => cf(server, 'PATCH', `${base}/${p.uuid}`, { backup_now: true }));
  const remove = (p: Plan) => act('Расписание удалено.', () => cf(server, 'DELETE', `${base}/${p.uuid}`));

  async function showRuns(p: Plan) {
    if (runsFor === p.uuid) {
      runsFor = '';
      return;
    }
    runsFor = p.uuid;
    runs = null;
    try {
      const r = listOf(await cf(server, 'GET', `${base}/${p.uuid}/executions`), 'executions');
      if (runsFor === p.uuid) runs = r;
    } catch (e) {
      if (runsFor === p.uuid) (runs = []), toast('error', errText(e), 9000);
    }
  }
</script>

<div class="cf-bar">
  <button class="btn sm" onclick={() => (adding = !adding)}><Plus size={13} /> расписание копий</button>
  <span class="grow"></span>
  <button class="btn sm ghost icon" title="Обновить" onclick={load} disabled={busy}><RefreshCw size={13} class={busy ? 'spin' : ''} /></button>
</div>
{#if adding}
  <div class="cf-confirm calm">
    <span class="row" style="gap:10px;flex-wrap:wrap">
      Делать копию
      <select bind:value={freq}>{#each freqs as [v, l]}<option value={v}>{l}</option>{/each}</select>
      {#if freq === 'custom'}<input class="mono" type="text" style="width:140px" bind:value={custom} />{/if}
      <label class="chk"><input type="checkbox" bind:checked={now} /> и первую сделать сейчас</label>
    </span>
    <button class="btn sm" onclick={() => (adding = false)}>Отмена</button>
    <button class="btn sm primary" onclick={add} disabled={busy}>Создать</button>
  </div>
{/if}
{#if err}
  <p class="bad small selectable" style="white-space:pre-wrap">{err}</p>
{:else if !plans}
  <div class="cf-spin"></div>
{:else if plans.length === 0}
  <p class="muted">Резервные копии этой базы не настроены.</p>
{:else}
  <table class="table compact">
    <thead><tr><th>Расписание</th><th>Состояние</th><th>Куда</th><th></th></tr></thead>
    <tbody>
      {#each plans as p (p.uuid)}
        <tr>
          <td><b>{freqLabel(p.frequency)}</b>{#if p.databases_to_backup}<div class="muted small mono">{p.databases_to_backup}</div>{/if}</td>
          <td><span class="pill {p.enabled ? 'mint' : 'dim'}">{p.enabled ? 'включено' : 'выключено'}</span></td>
          <td class="muted">{p.save_s3 ? 'сервер и хранилище S3' : 'на сервере'}</td>
          <td class="cf-actions"><div class="cf-acts">
            <button class="btn sm ghost" onclick={() => runNow(p)} disabled={busy}><Play size={13} /> сделать сейчас</button>
            <button class="btn sm ghost" class:active={runsFor === p.uuid} onclick={() => showRuns(p)}><History size={13} /> копии</button>
            <button class="btn sm ghost" onclick={() => toggle(p)} disabled={busy}>{p.enabled ? 'выключить' : 'включить'}</button>
            <button class="btn sm ghost icon" title="Удалить расписание" onclick={() => (removing = removing === p.uuid ? '' : p.uuid)} disabled={busy}><Trash2 size={13} /></button>
          </div></td>
        </tr>
        {#if removing === p.uuid}
          <tr><td colspan="4"><div class="cf-confirm"><span>Удалить это расписание? Уже сделанные копии на сервере останутся.</span><button class="btn sm" onclick={() => (removing = '')}>Отмена</button><button class="btn sm danger" onclick={() => remove(p)}>Удалить</button></div></td></tr>
        {/if}
        {#if runsFor === p.uuid}
          <tr><td colspan="4">
            <div class="cf-box" style="padding:6px 10px">
              {#if !runs}<div class="cf-spin"></div>
              {:else if runs.length === 0}<p class="muted small">Копий по этому расписанию ещё нет.</p>
              {:else}
                <table class="table compact">
                  <tbody>
                    {#each runs as r (r.uuid)}
                      <tr><td class="cf-nowrap">{when(r.created_at)}</td><td><span class="pill {r.status === 'success' ? 'mint' : r.status === 'failed' ? 'rose' : 'sky'}">{r.status === 'success' ? 'готово' : r.status === 'failed' ? 'ошибка' : r.status === 'running' ? 'идёт' : r.status}</span></td><td class="mono small">{r.filename}{#if r.message}<div class="bad">{r.message}</div>{/if}</td><td class="cf-nowrap muted">{bytes(r.size)}</td></tr>
                    {/each}
                  </tbody>
                </table>
              {/if}
            </div>
          </td></tr>
        {/if}
      {/each}
    </tbody>
  </table>
{/if}

<style>
  .small {
    font-size: 12px;
  }
  .chk {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    cursor: pointer;
  }
  select,
  input[type='text'] {
    font-size: 12.5px;
    padding: 4px 8px;
  }
  .btn.active {
    color: var(--accent);
  }
</style>
