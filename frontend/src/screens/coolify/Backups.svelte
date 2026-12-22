<script lang="ts">
  import { cf, listOf, when, bytes, query } from '../../lib/coolify';
  import { backupFields, retentionFields, encodeBackup } from '../../lib/coolify-fields';
  import { toast, errText } from '../../lib/state.svelte';
  import Fields, { initial, changes, freqLabel, type Group } from './Fields.svelte';
  import Restore from './Restore.svelte';
  import { Plus, RefreshCw, Trash2, Play, History, Pencil, RotateCcw } from 'lucide-svelte';

  let { server, uuid, name }: { server: string; uuid: string; name: string } = $props();

  type Plan = Record<string, any> & { uuid: string };
  type Run = { uuid: string; filename?: string; size?: number; created_at?: string; status?: string; message?: string | null };
  let plans = $state<Plan[] | null>(null);
  let err = $state('');
  let busy = $state(false);
  let form = $state<{ plan: Plan | null; was: Record<string, any>; values: Record<string, any> } | null>(null);
  let runsFor = $state('');
  let runs = $state<Run[] | null>(null);
  let removing = $state('');
  let alsoS3 = $state(false);
  let removingRun = $state('');
  let restore = $state<{ path: string; all: boolean } | null>(null);
  let s3 = $state<[string, string][]>([]);

  const base = $derived(`/databases/${uuid}/backups`);
  const pre = 'database_backup_';
  const groupsFor = (isNew: boolean): Group[] => [
    ...backupFields(s3, isNew),
    { title: 'Сколько хранить', fields: retentionFields(pre) },
    {
      title: 'Что копировать',
      fold: true,
      fields: [
        { key: 'databases_to_backup', label: 'Какие базы', hint: 'Через запятую. Пусто — основная база.' },
        { key: 'dump_all', label: 'Все базы сразу', type: 'bool' },
        ...(s3.length ? [{ key: 'disable_local_backup', label: 'Не оставлять копию на сервере', type: 'bool' as const, hint: 'Только если выбрано хранилище.' }] : []),
      ],
    },
  ];
  const groups = $derived(form ? groupsFor(!form.plan) : []);
  const diff = $derived(form ? changes(groups, form.was, form.values) : {});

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
    cf(server, 'GET', '/s3-storages').then((r) => (s3 = listOf(r).map((x) => [x.uuid, x.name]))).catch(() => (s3 = []));
  });

  async function act(what: string, fn: () => Promise<unknown>) {
    busy = true;
    try {
      await fn();
      toast('ok', what, 7000);
      form = null;
      removing = '';
      removingRun = '';
      await load();
      if (runsFor) await loadRuns();
    } catch (e) {
      toast('error', errText(e), 10000);
    } finally {
      busy = false;
    }
  }
  function openForm(plan: Plan | null) {
    if (form && form.plan?.uuid === plan?.uuid) {
      form = null;
      return;
    }
    const start: Record<string, any> = plan ? { ...plan, s3_storage_uuid: plan.save_s3 ? (plan.s3_storage_uuid ?? plan.s3_storage_uuids?.[0] ?? plan.s3?.uuid ?? '') : '' } : { frequency: 'daily', backup_now: true, [pre + 'retention_amount_locally']: 7 };
    const init = initial(groupsFor(!plan), (k) => start[k]);
    form = { plan, was: init, values: { ...init } };
  }
  function save() {
    const f = form!;
    if (f.plan) {
      const body: Record<string, any> = { ...diff };
      return void act('Расписание изменено.', () => cf(server, 'PATCH', `${base}/${f.plan!.uuid}`, encodeBackup(body)));
    }
    const body: Record<string, any> = { enabled: true };
    for (const [k, v] of Object.entries(f.values)) if (v !== '' && v !== null && v !== undefined) body[k] = v;
    void act('Расписание копий создано.', () => cf(server, 'POST', base, encodeBackup(body)));
  }
  const toggle = (p: Plan) => act(p.enabled ? 'Расписание выключено.' : 'Расписание включено.', () => cf(server, 'PATCH', `${base}/${p.uuid}`, { enabled: !p.enabled }));
  const runNow = (p: Plan) => act('Копия поставлена в очередь. Она появится в списке через минуту-другую.', () => cf(server, 'PATCH', `${base}/${p.uuid}`, { backup_now: true }));
  const remove = (p: Plan) =>
    act('Расписание и его копии удалены.', async () => {
      await cf(server, 'DELETE', `${base}/${p.uuid}` + query({ delete_s3: alsoS3 }));
      if (runsFor === p.uuid) runsFor = ''; // its copies are gone with it
    });
  const removeRun = (r: Run) => act('Копия удалена.', () => cf(server, 'DELETE', `${base}/${runsFor}/executions/${r.uuid}` + query({ delete_s3: alsoS3 })));

  async function loadRuns() {
    const id = runsFor;
    try {
      const r = listOf(await cf(server, 'GET', `${base}/${id}/executions`), 'executions');
      if (runsFor === id) runs = r;
    } catch (e) {
      if (runsFor === id) (runs = []), toast('error', errText(e), 9000);
    }
  }
  function showRuns(p: Plan) {
    if (runsFor === p.uuid) {
      runsFor = '';
      return;
    }
    runsFor = p.uuid;
    runs = null;
    void loadRuns();
  }
</script>

<div class="cf-bar">
  <button class="btn sm" onclick={() => openForm(null)}><Plus size={13} /> расписание копий</button>
  <button class="btn sm ghost" onclick={() => (restore = restore ? null : { path: '', all: false })}><RotateCcw size={13} /> восстановить из файла</button>
  <span class="grow"></span>
  <button class="btn sm ghost icon" title="Обновить" onclick={load} disabled={busy}><RefreshCw size={13} class={busy ? 'spin' : ''} /></button>
</div>
{#if restore}
  {#key restore.path}<Restore {server} base={`/databases/${uuid}`} {name} path={restore.path} all={restore.all} onclose={() => (restore = null)} />{/key}
{/if}
{#if form && !form.plan}{@render editor()}{/if}
{#if err}
  <p class="bad small selectable" style="white-space:pre-wrap">{err}</p>
{:else if !plans}
  <div class="cf-spin"></div>
{:else if plans.length === 0}
  <p class="muted">Резервные копии этой базы не настроены.</p>
{:else}
  <div class="table-wrap">
  <table class="table compact">
    <thead><tr><th>Расписание</th><th>Состояние</th><th>Куда</th><th></th></tr></thead>
    <tbody>
      {#each plans as p (p.uuid)}
        <tr>
          <td><b>{freqLabel(p.frequency)}</b>{#if p.databases_to_backup}<div class="muted small mono">{p.databases_to_backup}</div>{/if}</td>
          <td><span class="pill {p.enabled ? 'mint' : 'dim'}">{p.enabled ? 'включено' : 'выключено'}</span></td>
          <td class="muted">{p.save_s3 ? (p.disable_local_backup ? 'только хранилище' : 'сервер и хранилище') : 'на сервере'}</td>
          <td class="cf-actions"><div class="cf-acts">
            <button class="btn sm ghost" onclick={() => runNow(p)} disabled={busy}><Play size={13} /> сделать сейчас</button>
            <button class="btn sm ghost" class:active={runsFor === p.uuid} onclick={() => showRuns(p)}><History size={13} /> копии</button>
            <button class="btn sm ghost" onclick={() => toggle(p)} disabled={busy}>{p.enabled ? 'выключить' : 'включить'}</button>
            <button class="btn sm ghost icon" title="Изменить" onclick={() => openForm(p)} disabled={busy}><Pencil size={13} /></button>
            <button class="btn sm ghost icon" title="Удалить расписание" onclick={() => ((removing = removing === p.uuid ? '' : p.uuid), (alsoS3 = false))} disabled={busy}><Trash2 size={13} /></button>
          </div></td>
        </tr>
        {#if removing === p.uuid}
          <tr><td colspan="4"><div class="cf-confirm"><span>Удалить расписание вместе со всеми копиями, сделанными по нему? Чтобы копии остались, расписание можно просто выключить.{#if p.save_s3}<label class="chk"><input type="checkbox" bind:checked={alsoS3} /> удалить копии и из хранилища</label>{/if}</span><button class="btn sm" onclick={() => (removing = '')}>Отмена</button><button class="btn sm danger" onclick={() => remove(p)} disabled={busy}>Удалить с копиями</button></div></td></tr>
        {/if}
        {#if form?.plan?.uuid === p.uuid}<tr><td colspan="4">{@render editor()}</td></tr>{/if}
        {#if runsFor === p.uuid}
          <tr><td colspan="4">
            <div class="cf-box" style="padding:6px 10px">
              {#if !runs}<div class="cf-spin"></div>
              {:else if runs.length === 0}<p class="muted small">Копий по этому расписанию ещё нет.</p>
              {:else}
                <table class="table compact">
                  <tbody>
                    {#each runs as r (r.uuid)}
                      <tr><td class="cf-nowrap">{when(r.created_at)}</td><td><span class="pill {r.status === 'success' ? 'mint' : r.status === 'failed' ? 'rose' : 'sky'}">{r.status === 'success' ? 'готово' : r.status === 'failed' ? 'ошибка' : r.status === 'running' ? 'идёт' : r.status}</span></td><td class="mono small">{r.filename}{#if r.message && r.status === 'failed'}<div class="bad">{r.message}</div>{/if}</td><td class="cf-nowrap muted">{bytes(r.size)}</td>
                        <td class="cf-actions"><div class="cf-acts">
                          {#if r.status === 'success' && r.filename}<button class="btn sm ghost" onclick={() => (restore = { path: r.filename!, all: !!p.dump_all })}><RotateCcw size={13} /> восстановить</button>{/if}
                          <button class="btn sm ghost icon" title="Удалить копию" onclick={() => ((removingRun = removingRun === r.uuid ? '' : r.uuid), (alsoS3 = false))} disabled={busy}><Trash2 size={13} /></button>
                        </div></td></tr>
                      {#if removingRun === r.uuid}<tr><td colspan="5"><div class="cf-confirm"><span>Удалить эту копию? Вернуть её нельзя.{#if p.save_s3}<label class="chk"><input type="checkbox" bind:checked={alsoS3} /> удалить и из хранилища</label>{/if}</span><button class="btn sm" onclick={() => (removingRun = '')}>Отмена</button><button class="btn sm danger" onclick={() => removeRun(r)} disabled={busy}>Удалить</button></div></td></tr>{/if}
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
  </div>
{/if}

{#snippet editor()}
  {#if form}
    <div class="cf-box" style="padding:12px">
      <Fields {groups} bind:values={form.values} disabled={busy} />
      <div class="cf-bar" style="margin:12px 0 0"><span class="grow"></span><button class="btn sm" onclick={() => (form = null)}>Отмена</button><button class="btn sm primary" onclick={save} disabled={busy || (!!form.plan && Object.keys(diff).length === 0)}>{form.plan ? 'Сохранить' : 'Создать'}</button></div>
    </div>
  {/if}
{/snippet}

<style>
  .small {
    font-size: 12px;
  }
  .chk {
    display: flex;
    align-items: center;
    gap: 6px;
    margin-top: 6px;
    cursor: pointer;
  }
  .btn.active {
    color: var(--accent);
  }
</style>
