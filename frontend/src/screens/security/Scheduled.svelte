<script lang="ts">
  import type { desktop } from '../../../wailsjs/go/models';
  import { openFiles } from '../../lib/state.svelte';
  import { api } from '../../lib/events';
  import { createLoader } from '../../lib/load.svelte';
  import Waiting from '../../components/Waiting.svelte';
  import SecHead from '../../components/SecHead.svelte';
  import { AlertTriangle, FolderOpen } from 'lucide-svelte';

  let { server }: { server: desktop.ServerView } = $props();
  const L = createLoader(() => api.Scheduled(server.ID));
  let filter = $state<'mine' | 'all' | 'package'>('mine');
  $effect(() => {
    if (server.state === 'online' && !L.st.data && !L.st.busy) void L.load();
  });
  const v = $derived(L.st.data);
  const rows = $derived((v?.tasks ?? []).filter((t) => filter === 'all' || t.suspect || (filter === 'package' ? t.origin === 'package' : t.origin !== 'package')));
  const counts = $derived({
    mine: (v?.tasks ?? []).filter((t) => t.origin !== 'package' || t.suspect).length,
    package: (v?.tasks ?? []).filter((t) => t.origin === 'package').length,
  });
  const originPill: Record<string, { cls: string; label: string; hint: string }> = {
    package: { cls: 'dim', label: 'из пакета', hint: 'Пришло вместе с установленной программой' },
    admin: { cls: 'sky', label: 'добавлено вручную', hint: 'Не принадлежит ни одному пакету: его добавил администратор или программа' },
    user: { cls: 'amber', label: 'пользователя', hint: 'Личное расписание пользователя (crontab -e)' },
    bastion: { cls: 'mint', label: 'Bastion', hint: 'Страховочный откат Bastion' },
  };
  const kind: Record<string, string> = { cron: 'cron', periodic: 'cron', timer: 'таймер', at: 'один раз' };
  function dir(p: string) {
    return p.startsWith('/') ? p.slice(0, p.lastIndexOf('/')) || '/' : '';
  }
</script>

{#if server.state !== 'online'}
  <Waiting {server} text="Расписание читается с подключённого сервера." />
{:else}
  <div class="fade-in">
    <SecHead title="Что запускается по расписанию" sub="Задачи cron, таймеры systemd и разовые задания at — в одном списке. Майнеры и закладки чаще всего прячутся именно здесь, поэтому подозрительные команды подсвечены." busy={L.st.busy} at={v?.at as any} onrefresh={L.load} />
    {#if L.st.error}<p class="bad">{L.st.error}</p>{/if}
    {#if v}
      {#if v.suspects}
        <div class="card alarm"><AlertTriangle size={15} /> <b>Подозрительных заданий: {v.suspects}.</b> Если вы их не добавляли, сервер мог быть взломан: проверьте, откуда они взялись, прежде чем удалять.</div>
      {/if}
      <div class="chips">
        <button class="chip" class:active={filter === 'mine'} onclick={() => (filter = 'mine')}>Добавленные вручную · {counts.mine}</button>
        <button class="chip" class:active={filter === 'package'} onclick={() => (filter = 'package')}>Из пакетов · {counts.package}</button>
        <button class="chip" class:active={filter === 'all'} onclick={() => (filter = 'all')}>Все · {v.tasks.length}</button>
      </div>
      <div class="card" style="overflow-x:auto">
        <table class="table compact">
          <thead><tr><th>Когда</th><th>Что запускается</th><th>От имени</th><th>Откуда</th><th></th></tr></thead>
          <tbody>
            {#each rows as t}
              {@const o = originPill[t.origin] ?? originPill.admin}
              <tr class:sus={t.suspect}>
                <td class="when">{t.when || t.schedule}{#if t.when && t.schedule && t.when !== t.schedule}<div class="muted mono small">{t.schedule}</div>{/if}{#if t.next}<div class="muted small">следующий: {t.next}</div>{/if}</td>
                <td class="cmd mono" title={t.command}>{t.command}{#if t.suspect}<div class="why"><AlertTriangle size={12} /> {t.suspect}</div>{/if}</td>
                <td>{t.user || '—'}</td>
                <td class="small"><span class="muted">{kind[t.kind] ?? t.kind}</span> <span class="mono">{t.source}</span></td>
                <td class="nowrap" style="text-align:right">
                  <span class="pill {o.cls}" title={o.hint}>{o.label}</span>
                  {#if dir(t.source)}<button class="btn sm ghost icon" title="Открыть папку в «Файлах»" onclick={() => openFiles(dir(t.source))}><FolderOpen size={13} /></button>{/if}
                </td>
              </tr>
            {:else}
              <tr><td class="muted" colspan="5">{filter === 'mine' ? 'Ничего, кроме стандартных задач из пакетов.' : 'Заданий нет.'}</td></tr>
            {/each}
          </tbody>
        </table>
      </div>
    {:else if L.st.busy}
      <div class="empty"><div class="pulse muted">Собираю расписание…</div></div>
    {/if}
  </div>
{/if}

<style>
  .small {
    font-size: 11.5px;
  }
  .nowrap {
    white-space: nowrap;
  }
  .alarm {
    border-color: var(--rose);
    background: var(--rose-bg);
    color: var(--rose);
    display: flex;
    gap: 8px;
    align-items: center;
  }
  .chips {
    display: flex;
    gap: 6px;
    margin: 4px 0 10px;
  }
  .chip {
    padding: 4px 10px;
    border-radius: 999px;
    border: 1px solid var(--border);
    color: var(--text-3);
    font-size: 12px;
  }
  .chip.active {
    background: var(--accent-bg);
    color: var(--accent);
    border-color: transparent;
  }
  .when {
    min-width: 150px;
  }
  .cmd {
    font-size: 12px;
    max-width: 520px;
    word-break: break-all;
  }
  .why {
    color: var(--rose);
    font-family: var(--font-sans, inherit);
    margin-top: 4px;
    display: flex;
    gap: 5px;
    align-items: center;
  }
  tr.sus td {
    background: var(--rose-bg);
  }
</style>
