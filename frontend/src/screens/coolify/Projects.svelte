<script lang="ts">
  import { cf, listOf } from '../../lib/coolify';
  import { toast, errText } from '../../lib/state.svelte';
  import { Plus, RefreshCw, Trash2, Pencil, FolderTree, ChevronRight, ChevronDown } from 'lucide-svelte';

  let { server }: { server: string } = $props();

  type Project = { uuid: string; name: string; description?: string | null };
  type Env = { uuid?: string; name: string; description?: string | null };
  let projects = $state<Project[] | null>(null);
  let err = $state('');
  let busy = $state(false);
  let open = $state('');
  let envs = $state<Env[] | null>(null);
  let adding = $state(false);
  let draft = $state({ name: '', description: '' });
  let editing = $state<{ uuid: string; name: string; description: string } | null>(null);
  let removing = $state('');
  let newEnv = $state('');
  let removingEnv = $state('');

  async function load() {
    busy = true;
    try {
      projects = listOf(await cf(server, 'GET', '/projects')).sort((a: Project, b: Project) => a.name.localeCompare(b.name));
      err = '';
    } catch (e) {
      err = errText(e);
    } finally {
      busy = false;
    }
  }
  async function loadEnvs(uuid: string) {
    envs = null;
    try {
      const r = listOf(await cf(server, 'GET', `/projects/${uuid}/environments`), 'environments');
      if (open === uuid) envs = r;
    } catch (e) {
      if (open === uuid) (envs = []), toast('error', errText(e), 9000);
    }
  }
  function toggle(p: Project) {
    if (open === p.uuid) {
      open = '';
      return;
    }
    open = p.uuid;
    newEnv = '';
    removingEnv = '';
    void loadEnvs(p.uuid);
  }
  $effect(() => {
    void server;
    void load();
  });

  async function act(what: string, fn: () => Promise<unknown>, after?: () => void) {
    busy = true;
    try {
      await fn();
      toast('ok', what);
      adding = false;
      editing = null;
      removing = '';
      removingEnv = '';
      after?.();
      await load();
    } catch (e) {
      toast('error', errText(e), 10000);
    } finally {
      busy = false;
    }
  }
  const add = () => act(`Проект «${draft.name.trim()}» создан.`, () => cf(server, 'POST', '/projects', { name: draft.name.trim(), ...(draft.description.trim() ? { description: draft.description.trim() } : {}) }), () => (draft = { name: '', description: '' }));
  const rename = () => editing && act('Проект изменён.', () => cf(server, 'PATCH', `/projects/${editing!.uuid}`, { name: editing!.name.trim(), description: editing!.description.trim() }));
  const remove = (p: Project) => act(`Проект «${p.name}» удалён.`, () => cf(server, 'DELETE', `/projects/${p.uuid}`), () => open === p.uuid && (open = ''));
  const addEnv = (p: Project) => act(`Окружение «${newEnv.trim()}» создано.`, () => cf(server, 'POST', `/projects/${p.uuid}/environments`, { name: newEnv.trim() }), () => ((newEnv = ''), void loadEnvs(p.uuid)));
  const removeEnv = (p: Project, e: Env) => act(`Окружение «${e.name}» удалено.`, () => cf(server, 'DELETE', `/projects/${p.uuid}/environments/${encodeURIComponent(e.uuid ?? e.name)}`), () => void loadEnvs(p.uuid));
</script>

<div class="cf-bar">
  <p class="muted" style="margin:0">Проект — это папка для приложений, баз и сервисов. Внутри проекта есть окружения, например рабочее и тестовое.</p>
  <span class="grow"></span>
  <button class="btn sm" onclick={() => (adding = !adding)}><Plus size={13} /> проект</button>
  <button class="btn sm ghost icon" title="Обновить" onclick={load} disabled={busy}><RefreshCw size={13} class={busy ? 'spin' : ''} /></button>
</div>
{#if adding}
  <div class="cf-confirm calm">
    <span class="row" style="gap:8px;flex-wrap:wrap"><input type="text" placeholder="Название проекта" bind:value={draft.name} /><input type="text" placeholder="Описание (необязательно)" style="flex:1;min-width:200px" bind:value={draft.description} /></span>
    <button class="btn sm" onclick={() => (adding = false)}>Отмена</button>
    <button class="btn sm primary" onclick={add} disabled={busy || !draft.name.trim()}>Создать</button>
  </div>
{/if}

<div class="card">
  {#if err}
    <p class="bad small selectable" style="white-space:pre-wrap">{err}</p>
  {:else if !projects}
    <div class="cf-spin"></div>
  {:else if projects.length === 0}
    <p class="muted">Проектов пока нет.</p>
  {:else}
    <table class="table compact">
      <tbody>
        {#each projects as p (p.uuid)}
          <tr>
            <td>
              {#if editing?.uuid === p.uuid}
                <span class="row" style="gap:8px;flex-wrap:wrap"><input type="text" bind:value={editing.name} /><input type="text" placeholder="Описание" style="flex:1;min-width:200px" bind:value={editing.description} /></span>
              {:else}
                <button class="proj" onclick={() => toggle(p)}>
                  {#if open === p.uuid}<ChevronDown size={14} />{:else}<ChevronRight size={14} />{/if}
                  <FolderTree size={14} /> <b>{p.name}</b>{#if p.description}<span class="muted small">{p.description}</span>{/if}
                </button>
              {/if}
            </td>
            <td class="cf-actions"><div class="cf-acts">
              {#if editing?.uuid === p.uuid}
                <button class="btn sm" onclick={() => (editing = null)}>Отмена</button>
                <button class="btn sm primary" onclick={rename} disabled={busy || !editing.name.trim()}>Сохранить</button>
              {:else}
                <button class="btn sm ghost icon" title="Переименовать" onclick={() => (editing = { uuid: p.uuid, name: p.name, description: p.description ?? '' })}><Pencil size={13} /></button>
                <button class="btn sm ghost icon" title="Удалить проект" onclick={() => (removing = removing === p.uuid ? '' : p.uuid)}><Trash2 size={13} /></button>
              {/if}
            </div></td>
          </tr>
          {#if removing === p.uuid}
            <tr><td colspan="2"><div class="cf-confirm"><span>Удалить проект «{p.name}»? Coolify удалит его, только если внутри ничего не осталось.</span><button class="btn sm" onclick={() => (removing = '')}>Отмена</button><button class="btn sm danger" onclick={() => remove(p)} disabled={busy}>Удалить</button></div></td></tr>
          {/if}
          {#if open === p.uuid}
            <tr><td colspan="2">
              <div class="cf-box" style="padding:8px 12px">
                {#if !envs}<div class="cf-spin"></div>
                {:else}
                  <div class="envs">
                    {#each envs as e (e.uuid ?? e.name)}
                      <span class="env"><span class="mono">{e.name}</span><button title="Удалить окружение" onclick={() => (removingEnv = removingEnv === e.name ? '' : e.name)}>×</button></span>
                    {/each}
                    {#if envs.length === 0}<span class="muted small">Окружений нет.</span>{/if}
                    <span class="row" style="gap:6px"><input class="mono" type="text" placeholder="новое окружение" style="width:170px" bind:value={newEnv} onkeydown={(ev) => ev.key === 'Enter' && newEnv.trim() && addEnv(p)} /><button class="btn sm" onclick={() => addEnv(p)} disabled={busy || !newEnv.trim()}>добавить</button></span>
                  </div>
                  {#each envs.filter((e) => e.name === removingEnv) as e}
                    <div class="cf-confirm"><span>Удалить окружение «{e.name}»? Coolify откажет, если в нём что-то есть.</span><button class="btn sm" onclick={() => (removingEnv = '')}>Отмена</button><button class="btn sm danger" onclick={() => removeEnv(p, e)} disabled={busy}>Удалить</button></div>
                  {/each}
                {/if}
              </div>
            </td></tr>
          {/if}
        {/each}
      </tbody>
    </table>
  {/if}
</div>

<style>
  .small {
    font-size: 12px;
  }
  input[type='text'] {
    font-size: 12.5px;
    padding: 5px 9px;
  }
  .proj {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    text-align: left;
    padding: 4px 0;
  }
  .envs {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
  }
  .env {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    padding: 3px 4px 3px 10px;
    border: 1px solid var(--border);
    border-radius: 999px;
    background: var(--bg-2);
  }
  .env button {
    width: 18px;
    height: 18px;
    border-radius: 50%;
    color: var(--text-3);
    line-height: 1;
  }
  .env button:hover {
    background: var(--rose-bg);
    color: var(--rose);
  }
</style>
