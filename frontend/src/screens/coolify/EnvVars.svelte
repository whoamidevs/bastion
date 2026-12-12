<script lang="ts">
  import { cf, listOf } from '../../lib/coolify';
  import { toast, errText } from '../../lib/state.svelte';
  import { Plus, Pencil, Trash2, Eye, EyeOff, RefreshCw, ClipboardPaste } from 'lucide-svelte';

  // base is "/applications/<uuid>" and the like; previews exist only for applications.
  let { server, base, previews = false }: { server: string; base: string; previews?: boolean } = $props();

  type Env = { uuid?: string; id?: number; key: string; value?: string; real_value?: string; is_preview?: boolean; is_literal?: boolean; is_multiline?: boolean; is_shown_once?: boolean };
  let envs = $state<Env[] | null>(null);
  let err = $state('');
  let busy = $state(false);
  let showAll = $state(false);
  let shown = $state<Record<string, boolean>>({});
  let withPreviews = $state(false);
  let mode = $state<'' | 'add' | 'bulk'>('');
  let draft = $state({ key: '', value: '', is_literal: false, is_multiline: false, is_preview: false });
  let bulk = $state('');
  let editing = $state<{ id: string; value: string } | null>(null);
  let removing = $state('');

  const idOf = (e: Env) => e.uuid ?? String(e.id ?? e.key) + (e.is_preview ? ':p' : '');
  const valOf = (e: Env) => e.value ?? e.real_value;
  const list = $derived((envs ?? []).filter((e) => withPreviews || !e.is_preview).sort((a, b) => a.key.localeCompare(b.key)));
  const hidden = $derived(!!envs && envs.length > 0 && envs.every((e) => valOf(e) === undefined || valOf(e) === null));

  async function load() {
    busy = true;
    err = '';
    try {
      envs = listOf(await cf(server, 'GET', `${base}/envs`));
    } catch (e) {
      err = errText(e);
    } finally {
      busy = false;
    }
  }
  $effect(() => {
    void base;
    void load();
  });

  async function act(what: string, fn: () => Promise<unknown>) {
    busy = true;
    try {
      await fn();
      toast('ok', what);
      mode = '';
      editing = null;
      removing = '';
      await load();
    } catch (e) {
      toast('error', errText(e), 10000);
    } finally {
      busy = false;
    }
  }

  function add() {
    const key = draft.key.trim();
    const body: Record<string, unknown> = { key, value: draft.value, is_literal: draft.is_literal, is_multiline: draft.is_multiline };
    if (previews) body.is_preview = draft.is_preview;
    void act(`Переменная ${key} добавлена.`, async () => {
      await cf(server, 'POST', `${base}/envs`, body);
      draft = { key: '', value: '', is_literal: false, is_multiline: false, is_preview: false };
    });
  }
  function save(e: Env) {
    if (!editing) return;
    const body: Record<string, unknown> = { key: e.key, value: editing.value, is_literal: !!e.is_literal, is_multiline: !!e.is_multiline || editing.value.includes('\n') };
    if (previews) body.is_preview = !!e.is_preview;
    void act(`Переменная ${e.key} изменена.`, () => cf(server, 'PATCH', `${base}/envs`, body));
  }
  function remove(e: Env) {
    void act(`Переменная ${e.key} удалена.`, () => cf(server, 'DELETE', `${base}/envs/${e.uuid}`));
  }

  // KEY=VALUE lines as in a .env file: comments and blank lines are skipped,
  // one pair of quotes around the value is dropped.
  function parseEnv(text: string) {
    const out: { key: string; value: string }[] = [];
    for (const raw of text.split('\n')) {
      const line = raw.trim();
      if (!line || line.startsWith('#')) continue;
      const m = line.replace(/^export\s+/, '').match(/^([A-Za-z_][A-Za-z0-9_.-]*)\s*=\s*(.*)$/);
      if (!m) continue;
      let v = m[2];
      if (v.length >= 2 && ((v.startsWith('"') && v.endsWith('"')) || (v.startsWith("'") && v.endsWith("'")))) v = v.slice(1, -1);
      out.push({ key: m[1], value: v });
    }
    return out;
  }
  const parsed = $derived(parseEnv(bulk));
  function saveBulk() {
    void act(`Записано переменных: ${parsed.length}.`, async () => {
      await cf(server, 'PATCH', `${base}/envs/bulk`, { data: parsed });
      bulk = '';
    });
  }
</script>

<div class="cf-bar">
  <button class="btn sm" onclick={() => (mode = mode === 'add' ? '' : 'add')}><Plus size={13} /> добавить</button>
  <button class="btn sm ghost" onclick={() => (mode = mode === 'bulk' ? '' : 'bulk')}><ClipboardPaste size={13} /> вставить из .env</button>
  <span class="grow"></span>
  {#if previews}<label class="chk"><input type="checkbox" bind:checked={withPreviews} /> показывать для предпросмотров</label>{/if}
  <button class="btn sm ghost" onclick={() => (showAll = !showAll)} disabled={hidden}>{#if showAll}<EyeOff size={13} /> скрыть значения{:else}<Eye size={13} /> показать значения{/if}</button>
  <button class="btn sm ghost icon" title="Обновить" onclick={load} disabled={busy}><RefreshCw size={13} class={busy ? 'spin' : ''} /></button>
</div>

{#if mode === 'add'}
  <div class="cf-box form">
    <label><span>Имя</span><input class="mono" type="text" placeholder="DATABASE_URL" spellcheck="false" autocomplete="off" bind:value={draft.key} /></label>
    <label class="wide"><span>Значение</span><textarea class="mono" rows={draft.is_multiline ? 5 : 1} spellcheck="false" bind:value={draft.value}></textarea></label>
    <div class="flags">
      <label class="chk"><input type="checkbox" bind:checked={draft.is_multiline} /> несколько строк</label>
      <label class="chk" title="Coolify не будет подставлять в значение другие переменные вида $NAME"><input type="checkbox" bind:checked={draft.is_literal} /> не подставлять $ПЕРЕМЕННЫЕ</label>
      {#if previews}<label class="chk"><input type="checkbox" bind:checked={draft.is_preview} /> только для предпросмотров</label>{/if}
      <span class="grow"></span>
      <button class="btn sm" onclick={() => (mode = '')}>Отмена</button>
      <button class="btn sm primary" onclick={add} disabled={busy || !/^[A-Za-z_][A-Za-z0-9_.-]*$/.test(draft.key.trim())}>Добавить</button>
    </div>
  </div>
{:else if mode === 'bulk'}
  <div class="cf-box form">
    <label class="wide"><span>Строки вида ИМЯ=значение, как в файле .env</span><textarea class="mono" rows="8" spellcheck="false" placeholder={'API_KEY=abc123\nDEBUG=false'} bind:value={bulk}></textarea></label>
    <div class="flags">
      <span class="muted small">Переменные с такими именами будут изменены, новые добавлены. Остальные останутся как есть.</span>
      <span class="grow"></span>
      <button class="btn sm" onclick={() => (mode = '')}>Отмена</button>
      <button class="btn sm primary" onclick={saveBulk} disabled={busy || parsed.length === 0}>Записать {parsed.length || ''}</button>
    </div>
  </div>
{/if}

{#if err}
  <p class="bad small selectable">{err}</p>
{:else if !envs}
  <div class="cf-spin"></div>
{:else if list.length === 0}
  <p class="muted">Переменных окружения нет.</p>
{:else}
  {#if hidden}
    <p class="warn small">Coolify не отдаёт значения: у токена нет права видеть секреты. Нажмите «токен» вверху вкладки и создайте токен с полными правами.</p>
  {/if}
  <div class="table-wrap">
    <table class="table compact">
      <thead><tr><th>Имя</th><th>Значение</th><th></th></tr></thead>
      <tbody>
        {#each list as e (idOf(e))}
          {@const id = idOf(e)}
          {@const v = valOf(e)}
          <tr>
            <td class="key mono"><b>{e.key}</b>{#if e.is_preview}<span class="pill dim">предпросмотр</span>{/if}</td>
            <td class="val mono">
              {#if editing?.id === id}
                <textarea class="mono" rows={Math.min(10, Math.max(1, editing.value.split('\n').length))} spellcheck="false" bind:value={editing.value}></textarea>
              {:else if v === undefined || v === null}
                <span class="muted">скрыто</span>
              {:else if showAll || shown[id]}
                <span class="selectable">{v === '' ? '(пусто)' : v}</span>
              {:else}
                <button class="mask" title="Показать" onclick={() => (shown[id] = true)}>••••••••</button>
              {/if}
            </td>
            <td class="cf-actions"><div class="cf-acts">
              {#if editing?.id === id}
                <button class="btn sm" onclick={() => (editing = null)}>Отмена</button>
                <button class="btn sm primary" onclick={() => save(e)} disabled={busy}>Сохранить</button>
              {:else}
                <button class="btn sm ghost icon" title="Изменить" onclick={() => (editing = { id, value: v ?? '' })} disabled={busy}><Pencil size={13} /></button>
                <button class="btn sm ghost icon" title="Удалить" onclick={() => (removing = removing === id ? '' : id)} disabled={busy || !e.uuid}><Trash2 size={13} /></button>
              {/if}
            </div></td>
          </tr>
          {#if removing === id}
            <tr><td colspan="3"><div class="cf-confirm"><span>Удалить переменную {e.key}?</span><button class="btn sm" onclick={() => (removing = '')}>Отмена</button><button class="btn sm danger" onclick={() => remove(e)}>Удалить</button></div></td></tr>
          {/if}
        {/each}
      </tbody>
    </table>
  </div>
{/if}
<p class="cf-note">Новые значения попадают в контейнер после перезапуска или деплоя.</p>

<style>
  .form {
    display: grid;
    grid-template-columns: minmax(180px, 1fr) 2fr;
    gap: 10px;
    padding: 12px;
  }
  .form label:not(.chk) {
    display: flex;
    flex-direction: column;
    gap: 4px;
    min-width: 0;
    font-size: 12.5px;
  }
  .form .wide {
    grid-column: span 1;
  }
  .form textarea,
  .form input[type='text'] {
    width: 100%;
    font-size: 12.5px;
    resize: vertical;
  }
  .form .wide:first-child {
    grid-column: 1 / -1;
  }
  .flags {
    grid-column: 1 / -1;
    display: flex;
    align-items: center;
    gap: 14px;
    flex-wrap: wrap;
  }
  .flags .grow {
    flex: 1;
  }
  .chk {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font-size: 12.5px;
    cursor: pointer;
  }
  .small {
    font-size: 12px;
  }
  .key {
    width: 30%;
    min-width: 160px;
  }
  .key .pill {
    margin-left: 8px;
  }
  .val {
    white-space: pre-wrap;
  }
  .val textarea {
    width: 100%;
    font-size: 12.5px;
    resize: vertical;
  }
  .mask {
    color: var(--text-3);
    letter-spacing: 0.1em;
  }
  .mask:hover {
    color: var(--text);
  }
</style>
