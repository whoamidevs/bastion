<script lang="ts">
  import type { desktop } from '../../../wailsjs/go/models';
  import { app, toast, errText, openFiles } from '../../lib/state.svelte';
  import { api } from '../../lib/events';
  import { createLoader } from '../../lib/load.svelte';
  import { when } from '../../lib/format';
  import Waiting from '../../components/Waiting.svelte';
  import SecHead from '../../components/SecHead.svelte';
  import Diff from '../../components/Diff.svelte';
  import { Check, FolderOpen } from 'lucide-svelte';

  let { server }: { server: desktop.ServerView } = $props();
  const L = createLoader(() => api.ConfigWatch(server.ID));
  let busy = $state('');
  $effect(() => {
    L.auto(server.state === 'online');
  });
  const v = $derived(L.st.data);
  $effect(() => {
    if (v) app.drift[server.ID] = v.changes.map((c) => c.path);
  });

  async function accept(paths: string[]) {
    busy = paths.join('|') || 'all';
    try {
      await api.AcceptChanges(server.ID, paths);
      toast('ok', paths.length === 1 ? 'Изменение принято' : 'Изменения приняты');
      await L.load();
    } catch (e) {
      toast('error', errText(e));
    } finally {
      busy = '';
    }
  }
  const kind: Record<string, { cls: string; label: string }> = {
    changed: { cls: 'amber', label: 'изменён' },
    added: { cls: 'rose', label: 'появился' },
    removed: { cls: 'dim', label: 'удалён' },
  };
  function dir(p: string) {
    return p.slice(0, p.lastIndexOf('/')) || '/';
  }
</script>

{#if server.state !== 'online'}
  <Waiting {server} text="Файлы сравниваются с копией Bastion Terminal после подключения." />
{:else}
  <div class="fade-in">
    <SecHead title="Изменения настроек не через Bastion Terminal" sub="Bastion Terminal хранит копию файлов, которые решают, кто может войти и что запускается от root: настройки SSH, ключи, sudo, расписание, список пользователей, службы. После каждого изменения через Bastion Terminal копия обновляется — всё остальное появится здесь." busy={L.st.busy} at={v?.at as any} onrefresh={L.load}>
      {#if v && v.changes.length > 1}<button class="btn sm" disabled={busy !== ''} onclick={() => accept([])}><Check size={13} /> Это всё я — принять</button>{/if}
    </SecHead>
    {#if L.st.error}<p class="bad">{L.st.error}</p>{/if}
    {#if v}
      {#if v.fresh}
        <div class="card ok-card">✔ Bastion Terminal запомнил текущее состояние {v.watched} файлов. Теперь любое изменение, сделанное не через Bastion Terminal, появится здесь и в уведомлении при подключении.</div>
      {:else if v.changes.length === 0}
        <div class="card ok-card">✔ С {when(v.baseline_at as any)} ничего не менялось ({v.watched} файлов под наблюдением).</div>
      {/if}
      {#each v.changes as c}
        {@const k = kind[c.kind] ?? kind.changed}
        <div class="card">
          <div class="ch">
            <span class="pill {k.cls}">{k.label}</span>
            <b>{c.title}</b>
            <span class="mono muted small">{c.path}</span>
            <span class="grow"></span>
            {#if c.kind !== 'removed'}<button class="btn sm ghost icon" title="Открыть папку в «Файлах»" onclick={() => openFiles(dir(c.path))}><FolderOpen size={13} /></button>{/if}
            <button class="btn sm" disabled={busy !== ''} onclick={() => accept([c.path])} title="Изменение сделали вы или ваши коллеги — запомнить новое состояние"><Check size={13} /> Это я</button>
          </div>
          {#if c.note}<p class="note small">{c.note}</p>{/if}
          {#if c.diff}<div style="margin-top:8px"><Diff text={c.diff} /></div>{/if}
        </div>
      {/each}
      {#if !v.fresh}<p class="muted small">Копия от {when(v.baseline_at as any)}. Хранится только на этом компьютере.</p>{/if}
    {:else if L.st.busy}
      <div class="empty"><div class="pulse muted">Сравниваю файлы с копией…</div></div>
    {/if}
  </div>
{/if}

<style>
  .small {
    font-size: 12px;
  }
  .ok-card {
    color: var(--mint);
  }
  .ch {
    display: flex;
    gap: 8px;
    align-items: center;
    flex-wrap: wrap;
  }
  .grow {
    flex: 1;
  }
  .note {
    margin-top: 8px;
    color: var(--text-2);
    padding: 8px 10px;
    border-radius: var(--radius-s);
    background: var(--bg-2);
  }
</style>
