<script lang="ts">
  // What is done to a resource as a whole: tags, another environment, a copy,
  // more servers.
  import { cf, listOf, type Kind } from '../../lib/coolify';
  import { toast, errText } from '../../lib/state.svelte';
  import { X } from 'lucide-svelte';

  let { server, kind, base, title, onopen, onchanged }: { server: string; kind: Kind; base: string; title: string; onopen: (uuid: string, name: string) => void; onchanged: () => void } = $props();

  let tags = $state<any[] | null>(null);
  let newTag = $state('');
  let projects = $state<any[]>([]);
  let envs = $state<any[]>([]);
  let project = $state('');
  let env = $state('');
  let dests = $state<{ uuid: string; label: string; server: string }[]>([]);
  let attached = $state<any[]>([]);
  let copy = $state({ dest: '', name: '', data: false });
  let more = $state('');
  let busy = $state(false);
  let ask = $state<'' | 'move'>('');
  let err = $state('');

  const primary = $derived(attached.find((d) => d.is_primary)?.server_uuid);

  async function load() {
    try {
      const [t, p, d, s] = await Promise.all([cf(server, 'GET', `${base}/tags`), cf(server, 'GET', '/projects'), cf(server, 'GET', '/destinations'), cf(server, 'GET', '/servers')]);
      tags = listOf(t);
      projects = listOf(p);
      project ||= projects[0]?.uuid ?? '';
      const names = new Map(listOf(s).map((x) => [x.uuid, x.name]));
      dests = listOf(d).map((x) => ({ uuid: x.uuid, server: x.server_uuid, label: `${names.get(x.server_uuid) ?? x.server_uuid} · ${x.name}` }));
      copy.dest ||= dests[0]?.uuid ?? '';
      if (kind === 'application') attached = listOf(await cf(server, 'GET', `${base}/destinations`));
      err = '';
    } catch (e) {
      err = errText(e);
    }
  }
  $effect(() => {
    void base;
    void load();
  });
  $effect(() => {
    const p = project;
    if (!p) return;
    cf(server, 'GET', `/projects/${p}/environments`)
      .then((r) => {
        if (project !== p) return;
        envs = listOf(r, 'environments');
        env = envs[0]?.uuid ?? '';
      })
      .catch(() => (envs = []));
  });

  async function act(fn: () => Promise<string>) {
    busy = true;
    ask = '';
    try {
      toast('ok', await fn(), 8000);
      await load();
      onchanged();
    } catch (e) {
      toast('error', errText(e), 12000);
    } finally {
      busy = false;
    }
  }
  const addTag = () => act(async () => (await cf(server, 'POST', `${base}/tags`, { tag_name: newTag.trim() }), (newTag = ''), 'Метка добавлена.'));
  const clone = () =>
    act(async () => {
      const r = await cf<any>(server, 'POST', `${base}/clone`, { destination_uuid: copy.dest, clone_volumes: copy.data, ...(copy.name.trim() ? { name: copy.name.trim() } : {}) });
      if (r?.uuid) onopen(r.uuid, copy.name.trim() || title);
      return 'Копия создана. Запустите её, когда проверите настройки.';
    });
</script>

{#if err}<p class="bad selectable" style="white-space:pre-wrap">{err}</p>{:else if !tags}<div class="cf-spin"></div>{:else}
  <section>
    <h4>Метки</h4>
    <p class="muted">По метке можно задеплоить сразу несколько приложений: раздел «Команда и журнал».</p>
    <div class="line">
      {#each tags as t (t.uuid)}<span class="chip">{t.name}<button title="Убрать метку" onclick={() => act(async () => (await cf(server, 'DELETE', `${base}/tags/${t.uuid}`), 'Метка убрана.'))} disabled={busy}><X size={12} /></button></span>{/each}
      <input type="text" placeholder="новая метка" bind:value={newTag} onkeydown={(e) => e.key === 'Enter' && newTag.trim().length > 1 && addTag()} />
      <button class="btn sm" onclick={addTag} disabled={busy || newTag.trim().length < 2}>добавить</button>
    </div>
  </section>

  <section>
    <h4>Перенести в другое окружение</h4>
    <p class="muted">Меняется только место в списке Coolify. Контейнеры, адреса и данные остаются как есть.</p>
    <div class="line">
      <select aria-label="Проект" bind:value={project}>{#each projects as p}<option value={p.uuid}>{p.name}</option>{/each}</select>
      <select aria-label="Окружение" bind:value={env}>{#each envs as e}<option value={e.uuid}>{e.name}</option>{/each}</select>
      <button class="btn sm" onclick={() => (ask = 'move')} disabled={busy || !env}>перенести</button>
    </div>
    {#if ask === 'move'}<div class="cf-confirm calm"><span>Перенести «{title}» в «{projects.find((p) => p.uuid === project)?.name} / {envs.find((e) => e.uuid === env)?.name}»?</span><button class="btn sm" onclick={() => (ask = '')}>Отмена</button><button class="btn sm primary" onclick={() => act(async () => (await cf(server, 'POST', `${base}/move`, { environment_uuid: env }), 'Перенесено.'))}>Перенести</button></div>{/if}
  </section>

  <section>
    <h4>Сделать копию</h4>
    <p class="muted">Новый ресурс с теми же настройками и переменными, на этом же или на другом сервере.</p>
    <div class="line">
      <input type="text" placeholder="название копии" bind:value={copy.name} />
      <select aria-label="Куда" bind:value={copy.dest}>{#each dests as d}<option value={d.uuid}>{d.label}</option>{/each}</select>
      <label class="chk"><input type="checkbox" bind:checked={copy.data} /> вместе с данными</label>
      <button class="btn sm" onclick={clone} disabled={busy || !copy.dest}>скопировать</button>
    </div>
    {#if copy.data}<p class="cf-note">Пока данные копируются, исходный ресурс будет остановлен.</p>{/if}
  </section>

  {#if kind === 'application' && new Set(dests.map((d) => d.server)).size > 1}
    <section>
        <h4>Запускать ещё и на других серверах</h4>
        <div class="line">
          {#each attached.filter((d) => !d.is_primary) as d (d.uuid)}<span class="chip">{dests.find((x) => x.uuid === d.uuid)?.label ?? d.name}<button title="Убрать сервер" onclick={() => act(async () => (await cf(server, 'DELETE', `${base}/destinations/${d.uuid}`), 'Сервер убран.'))} disabled={busy}><X size={12} /></button></span>{/each}
          <select aria-label="Ещё один сервер" bind:value={more}><option value="">сервер…</option>{#each dests.filter((d) => d.server !== primary) as d}<option value={d.uuid}>{d.label}</option>{/each}</select>
          <button class="btn sm" onclick={() => act(async () => (await cf(server, 'POST', `${base}/destinations`, { destination_uuid: more }), 'Сервер добавлен. Запустите деплой.'))} disabled={busy || !more}>добавить</button>
        </div>
    </section>
  {/if}
{/if}

<style>
  section + section {
    margin-top: 20px;
    padding-top: 16px;
    border-top: 1px solid var(--border);
  }
  h4 {
    margin: 0 0 4px;
  }
  p {
    margin: 0 0 8px;
  }
  .line {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
  }
  .line select,
  .line input[type='text'] {
    font-size: 12.5px;
    max-width: 280px;
  }
  .chk {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font-size: 12.5px;
    cursor: pointer;
  }
  .chip {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 3px 6px 3px 10px;
    border: 1px solid var(--border);
    border-radius: 999px;
    background: var(--bg-2);
    font-size: 12.5px;
  }
  .chip button {
    display: inline-flex;
    color: var(--text-3);
  }
  .chip button:hover {
    color: var(--rose);
  }
</style>
