<script lang="ts">
  // Loads a backup into a running database and follows how it goes.
  import { cf, listOf } from '../../lib/coolify';
  import { errText } from '../../lib/state.svelte';
  import Fields, { type Group } from './Fields.svelte';

  // base: "/databases/<uuid>" or a database inside a service.
  let { server, base, name, path = '', all = false, onclose }: { server: string; base: string; name: string; path?: string; all?: boolean; onclose: () => void } = $props();

  let v = $state<Record<string, any>>({ source: 'server', path: '', replace_existing: false, dump_all: false });
  let s3 = $state<[string, string][]>([]);
  let sure = $state(false);
  let job = $state<{ id: number; status: string; output: string } | null>(null);
  let err = $state('');
  let busy = $state(false);

  $effect(() => {
    v.path = path;
    v.dump_all = all;
  });
  $effect(() => {
    void base;
    cf(server, 'GET', '/s3-storages')
      .then((r) => {
        s3 = listOf(r).map((x) => [x.uuid, x.name]);
        v.s3_storage_uuid ??= s3[0]?.[0];
      })
      .catch(() => (s3 = []));
  });
  const groups = $derived<Group[]>([
    {
      fields: [
        { key: 'source', label: 'Где лежит копия', type: 'select', options: [['server', 'на сервере базы'], ...(s3.length ? [['s3', 'в хранилище копий'] as [string, string]] : [])] },
        ...(v.source === 's3' ? [{ key: 's3_storage_uuid', label: 'Хранилище', type: 'select' as const, options: s3 }] : []),
        { key: 'path', label: 'Путь к файлу', wide: true, placeholder: '/root/dump.sql.gz', hint: 'Свой файл можно сначала загрузить на сервер во вкладке «Файлы».' },
        { key: 'dump_all', label: 'В копии все базы сразу', type: 'bool' },
        { key: 'replace_existing', label: 'Сначала удалить то, что есть в базе', type: 'bool', hint: 'Иначе восстановление остановится на уже существующих таблицах.' },
      ],
    },
  ]);
  const ended = (s?: string) => !!s && ['finished', 'error', 'killed', 'cancelled', 'closed'].includes(s);

  async function start() {
    sure = false;
    busy = true;
    err = '';
    try {
      const body: Record<string, unknown> = { source: v.source, path: String(v.path).trim(), dump_all: !!v.dump_all, replace_existing: !!v.replace_existing };
      if (v.source === 's3') body.s3_storage_uuid = v.s3_storage_uuid;
      const r = await cf<any>(server, 'POST', `${base}/imports`, body);
      job = { id: r.id, status: r.status ?? 'queued', output: '' };
    } catch (e) {
      err = errText(e);
    } finally {
      busy = false;
    }
  }
  $effect(() => {
    const id = job?.id;
    if (!id) return;
    const t = setInterval(async () => {
      if (ended(job?.status)) return clearInterval(t);
      try {
        const r = await cf<any>(server, 'GET', `${base}/imports/${id}`);
        if (job?.id === id) job = { id, status: r.status, output: r.output ?? '' };
      } catch {
        /* the next poll tells */
      }
    }, 2500);
    return () => clearInterval(t);
  });
</script>

<div class="cf-box pad">
  {#if job}
    <div class="cf-bar"><b>{job.status === 'finished' ? 'База восстановлена.' : ended(job.status) ? 'Восстановить не удалось.' : 'Восстанавливаю…'}</b><span class="grow"></span><button class="btn sm" onclick={onclose}>Закрыть</button></div>
    {#if !ended(job.status)}<div class="cf-spin"></div>{/if}
    {#if job.output}<pre class="cf-pre selectable">{job.output}</pre>{/if}
  {:else}
    <Fields {groups} bind:values={v} disabled={busy} />
    {#if err}<p class="bad selectable" style="white-space:pre-wrap">{err}</p>{/if}
    {#if sure}
      <div class="cf-confirm"><span>Восстановить «{name}» из копии? {v.replace_existing ? 'Всё, что сейчас в базе, будет удалено и заменено содержимым копии.' : 'Содержимое копии добавится к тому, что есть в базе.'}</span><button class="btn sm" onclick={() => (sure = false)}>Отмена</button><button class="btn sm danger" onclick={start}>Восстановить</button></div>
    {:else}
      <div class="cf-bar" style="margin:12px 0 0"><span class="grow"></span><button class="btn sm" onclick={onclose} disabled={busy}>Отмена</button><button class="btn sm primary" onclick={() => (sure = true)} disabled={busy || !String(v.path).trim() || (v.source === 's3' && !v.s3_storage_uuid)}>Восстановить…</button></div>
    {/if}
  {/if}
</div>

<style>
  .pad {
    padding: 12px;
  }
</style>
