<script lang="ts">
  import { cf, listOf, when, bytes, query } from '../../lib/coolify';
  import { encodeBackup, backupFields, retentionFields } from '../../lib/coolify-fields';
  import { toast, errText } from '../../lib/state.svelte';
  import Fields, { type Group } from './Fields.svelte';
  import { Plus, RefreshCw, Trash2, Pencil, HardDrive, FileText, Folder, Archive, Play } from 'lucide-svelte';

  // parts: containers of a service, one of which gets the new storage.
  let { server, base, parts = [] }: { server: string; base: string; parts?: { uuid: string; name: string }[] } = $props();

  type Store = { uuid: string; id: number; name?: string; fs_path?: string; mount_path: string; content?: string | null; is_directory?: boolean; is_host_file?: boolean; resource_uuid?: string; type: 'persistent' | 'file' };
  let list = $state<Store[] | null>(null);
  let err = $state('');
  let busy = $state(false);
  let adding = $state(false);
  let v = $state<Record<string, any>>({ kind: 'volume' });
  let edit = $state<{ uuid: string; values: Record<string, any> } | null>(null);
  let removing = $state('');
  let copies = $state<{ uuid: string; none: boolean; runs: any[] | null; form: Record<string, any> | null; removing: boolean } | null>(null);
  let s3 = $state<[string, string][]>([]);

  const partName = (uuid?: string) => parts.find((p) => p.uuid === uuid)?.name ?? '';

  async function load() {
    busy = true;
    try {
      const r = await cf<any>(server, 'GET', `${base}/storages`);
      list = [...(r?.persistent_storages ?? []).map((s: any) => ({ ...s, type: 'persistent' })), ...(r?.file_storages ?? []).map((s: any) => ({ ...s, type: 'file' }))];
      err = '';
    } catch (e) {
      err = errText(e);
    } finally {
      busy = false;
    }
  }
  $effect(() => {
    void base;
    void load();
    cf(server, 'GET', '/s3-storages').then((r) => (s3 = listOf(r).map((x) => [x.uuid, x.name]))).catch(() => (s3 = []));
  });

  const addGroups = $derived<Group[]>([
    {
      fields: [
        { key: 'kind', label: 'Что подключить', type: 'select', options: [['volume', 'том Docker — для данных'], ['file', 'файл с текстом'], ['dir', 'папку с сервера']] },
        ...(parts.length ? [{ key: 'resource_uuid', label: 'К какой части сервиса', type: 'select' as const, required: true, options: parts.map((p) => [p.uuid, p.name] as [string, string]) }] : []),
        ...(v.kind === 'volume' ? [{ key: 'name', label: 'Название тома', required: true, placeholder: 'data' }] : []),
        ...(v.kind === 'dir' ? [{ key: 'fs_path', label: 'Папка на сервере', required: true, placeholder: './uploads', hint: 'Путь от папки приложения или полный.' }] : []),
        { key: 'mount_path', label: 'Где она будет в контейнере', required: true, placeholder: v.kind === 'file' ? '/app/config.yml' : '/app/data' },
        ...(v.kind === 'file' ? [{ key: 'content', label: 'Содержимое файла', type: 'area' as const, rows: 8 }] : []),
      ],
    },
  ]);
  const missing = $derived(addGroups[0].fields.some((f) => f.required && !String(v[f.key] ?? '').trim()));

  async function act(what: string, fn: () => Promise<unknown>) {
    busy = true;
    try {
      await fn();
      toast('ok', what, 7000);
      adding = false;
      edit = null;
      removing = '';
      await load();
      return true;
    } catch (e) {
      toast('error', errText(e), 12000);
      return false;
    } finally {
      busy = false;
    }
  }
  const after = 'Подействует после деплоя или перезапуска.';
  async function add() {
    const body: Record<string, unknown> = { type: v.kind === 'volume' ? 'persistent' : 'file', mount_path: String(v.mount_path).trim() };
    if (parts.length) body.resource_uuid = v.resource_uuid;
    if (v.kind === 'volume') body.name = String(v.name).trim();
    if (v.kind === 'dir') Object.assign(body, { is_directory: true, fs_path: String(v.fs_path).trim() });
    if (v.kind === 'file' && v.content) body.content = v.content;
    if (await act(`Добавлено. ${after}`, () => cf(server, 'POST', `${base}/storages`, body))) v = { kind: v.kind, resource_uuid: v.resource_uuid };
  }
  const editGroups = (s: Store): Group[] => [
    { fields: [...(s.type === 'persistent' ? [{ key: 'name', label: 'Название тома' }] : []), { key: 'mount_path', label: 'Где в контейнере' }, ...(s.type === 'file' && !s.is_directory && !s.is_host_file ? [{ key: 'content', label: 'Содержимое файла', type: 'area' as const, rows: 12 }] : [])] },
  ];
  function save(s: Store) {
    const body: Record<string, unknown> = { uuid: s.uuid, type: s.type };
    for (const f of editGroups(s)[0].fields) if (edit!.values[f.key] !== ((s as any)[f.key] ?? '')) body[f.key] = edit!.values[f.key];
    void act(`Сохранено. ${after}`, () => cf(server, 'PATCH', `${base}/storages`, body));
  }

  // Copies of a volume or a folder. Coolify tells about runs only when a
  // schedule exists; its settings themselves cannot be read back.
  const copyPath = (uuid: string) => `${base}/storages/${uuid}/backups`;
  async function showCopies(s: Store) {
    if (copies?.uuid === s.uuid) {
      copies = null;
      return;
    }
    copies = { uuid: s.uuid, none: false, runs: null, form: null, removing: false };
    await loadCopies();
  }
  async function loadCopies() {
    const c = copies;
    if (!c) return;
    try {
      const r = await cf<any>(server, 'GET', `${copyPath(c.uuid)}/executions` + query({ per_page: 20 }));
      if (copies?.uuid === c.uuid) copies = { ...copies, none: false, runs: listOf(r, 'executions') };
    } catch (e: any) {
      if (copies?.uuid !== c.uuid) return;
      if (e?.code === 404) copies = { ...copies, none: true, runs: [] };
      else (copies = null), toast('error', errText(e), 9000);
    }
  }
  const copyGroups = $derived<Group[]>([
    ...backupFields(s3, false),
    { fields: [...retentionFields(), { key: 'stop_during_backup', label: 'Останавливать на время копирования', type: 'bool', hint: 'Надёжнее для файлов, которые постоянно меняются.' }] },
  ]);
  async function copyAct(what: string, fn: () => Promise<unknown>) {
    busy = true;
    try {
      await fn();
      toast('ok', what, 7000);
      if (copies) copies = { ...copies, form: null, removing: false };
      await loadCopies();
    } catch (e) {
      toast('error', errText(e), 12000);
    } finally {
      busy = false;
    }
  }
  function saveCopies() {
    const f = copies!.form!;
    const body: Record<string, any> = { enabled: true };
    for (const g of copyGroups) for (const x of g.fields) if (f[x.key] !== null && f[x.key] !== undefined) body[x.key] = f[x.key];
    const uuid = copies!.uuid;
    void copyAct('Расписание копий сохранено.', () => cf(server, 'PUT', copyPath(uuid), encodeBackup(body)));
  }
</script>

<div class="cf-bar">
  <p class="muted about">Всё, что лежит вне томов и папок из этого списка, пропадает при каждом деплое.</p>
  <span class="grow"></span>
  <button class="btn sm" onclick={() => ((adding = !adding), !v.resource_uuid && (v.resource_uuid = parts[0]?.uuid))}><Plus size={13} /> подключить</button>
  <button class="btn sm ghost icon" title="Обновить" onclick={load} disabled={busy}><RefreshCw size={13} class={busy ? 'spin' : ''} /></button>
</div>
{#if adding}
  <div class="cf-box pad">
    <Fields groups={addGroups} bind:values={v} disabled={busy} />
    <div class="cf-bar" style="margin:12px 0 0"><span class="grow"></span><button class="btn sm" onclick={() => (adding = false)}>Отмена</button><button class="btn sm primary" onclick={add} disabled={busy || missing}>Подключить</button></div>
  </div>
{/if}
{#if err}
  <p class="bad small selectable" style="white-space:pre-wrap">{err}</p>
{:else if !list}
  <div class="cf-spin"></div>
{:else if list.length === 0}
  <p class="muted">Ни томов, ни папок, ни файлов не подключено.</p>
{:else}
  <div class="table-wrap">
    <table class="table compact">
      <thead><tr><th>Что</th><th>Где в контейнере</th><th></th></tr></thead>
      <tbody>
        {#each list as s (s.uuid)}
          <tr>
            <td><b class="ico">{#if s.type === 'persistent'}<HardDrive size={13} />{:else if s.is_directory}<Folder size={13} />{:else}<FileText size={13} />{/if} <span class="mono">{s.name ?? s.fs_path}</span></b>{#if partName(s.resource_uuid)}<div class="muted small">{partName(s.resource_uuid)}</div>{/if}</td>
            <td class="mono">{s.mount_path}</td>
            <td class="cf-actions"><div class="cf-acts">
              {#if s.type === 'persistent' || s.is_directory}<button class="btn sm ghost" class:active={copies?.uuid === s.uuid} onclick={() => showCopies(s)}><Archive size={13} /> копии</button>{/if}
              <button class="btn sm ghost icon" title="Изменить" onclick={() => (edit = edit?.uuid === s.uuid ? null : { uuid: s.uuid, values: { name: s.name ?? '', mount_path: s.mount_path, content: s.content ?? '' } })} disabled={busy}><Pencil size={13} /></button>
              <button class="btn sm ghost icon" title="Отключить" onclick={() => (removing = removing === s.uuid ? '' : s.uuid)} disabled={busy}><Trash2 size={13} /></button>
            </div></td>
          </tr>
          {#if removing === s.uuid}
            <tr><td colspan="3"><div class="cf-confirm"><span>Отключить {s.mount_path}? После деплоя приложение перестанет видеть эти данные.</span><button class="btn sm" onclick={() => (removing = '')}>Отмена</button><button class="btn sm danger" onclick={() => act(`Отключено. ${after}`, () => cf(server, 'DELETE', `${base}/storages/${s.uuid}`))} disabled={busy}>Отключить</button></div></td></tr>
          {/if}
          {#if edit?.uuid === s.uuid}
            <tr><td colspan="3"><div class="cf-box pad">
              <Fields groups={editGroups(s)} bind:values={edit.values} disabled={busy} />
              <div class="cf-bar" style="margin:12px 0 0"><span class="grow"></span><button class="btn sm" onclick={() => (edit = null)}>Отмена</button><button class="btn sm primary" onclick={() => save(s)} disabled={busy}>Сохранить</button></div>
            </div></td></tr>
          {/if}
          {#if copies?.uuid === s.uuid}
            <tr><td colspan="3"><div class="cf-box pad">
              {#if !copies.runs}<div class="cf-spin"></div>
              {:else}
                <div class="cf-bar">
                  <span class="muted">{copies.none ? 'Копии этих данных не делаются.' : copies.runs.length ? '' : 'Расписание задано, копий ещё нет.'}</span>
                  <span class="grow"></span>
                  {#if !copies.none}<button class="btn sm ghost" onclick={() => copyAct('Копия поставлена в очередь.', () => cf(server, 'POST', `${copyPath(s.uuid)}/run`))} disabled={busy}><Play size={13} /> сделать сейчас</button>{/if}
                  <button class="btn sm" onclick={() => copies && (copies = { ...copies, form: copies.form ? null : { frequency: 'daily', s3_storage_uuid: '', retention_amount_locally: 7, retention_days_locally: 0, retention_amount_s3: 7, retention_days_s3: 0, stop_during_backup: false } })}>{copies.none ? 'делать копии' : 'задать расписание заново'}</button>
                  {#if !copies.none}<button class="btn sm ghost" onclick={() => copies && (copies = { ...copies, removing: !copies.removing })}><Trash2 size={13} /> убрать</button>{/if}
                </div>
                {#if copies.removing}<div class="cf-confirm"><span>Убрать расписание вместе со всеми сделанными по нему копиями? Нужные сначала скачайте.</span><button class="btn sm" onclick={() => copies && (copies = { ...copies, removing: false })}>Отмена</button><button class="btn sm danger" onclick={() => copyAct('Расписание и его копии удалены.', () => cf(server, 'DELETE', copyPath(s.uuid)))} disabled={busy}>Убрать</button></div>{/if}
                {#if copies.form}
                  <Fields groups={copyGroups} bind:values={copies.form} disabled={busy} />
                  <div class="cf-bar" style="margin:12px 0"><span class="grow"></span><button class="btn sm primary" onclick={saveCopies} disabled={busy}>Сохранить расписание</button></div>
                {/if}
                {#each copies.runs as r (r.uuid)}
                  <div class="run"><span class="cf-nowrap">{when(r.created_at)}</span><span class="pill {r.status === 'success' ? 'mint' : r.status === 'failed' ? 'rose' : 'sky'}">{r.status === 'success' ? 'готово' : r.status === 'failed' ? 'ошибка' : 'идёт'}</span><span class="mono small selectable">{r.filename ?? ''} {bytes(r.size)}{#if r.message && r.status === 'failed'}<div class="bad">{r.message}</div>{/if}</span></div>
                {/each}
              {/if}
            </div></td></tr>
          {/if}
        {/each}
      </tbody>
    </table>
  </div>
{/if}

<style>
  .about {
    margin: 0;
  }
  .small {
    font-size: 12px;
  }
  .pad {
    padding: 12px;
  }
  .ico {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    overflow-wrap: anywhere;
  }
  .btn.active {
    color: var(--accent);
  }
  .run {
    display: grid;
    grid-template-columns: auto auto minmax(0, 1fr);
    align-items: center;
    gap: 10px;
    padding: 4px 0;
    overflow-wrap: anywhere;
  }
</style>
