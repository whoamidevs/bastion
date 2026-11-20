<script lang="ts">
  import type { desktop } from '../../../wailsjs/go/models';
  import { openPlaybook } from '../../lib/state.svelte';
  import { api } from '../../lib/events';
  import { createLoader } from '../../lib/load.svelte';
  import Waiting from '../../components/Waiting.svelte';
  import SecHead from '../../components/SecHead.svelte';
  import { Lock, ShieldPlus } from 'lucide-svelte';

  let { server }: { server: desktop.ServerView } = $props();
  const L = createLoader(() => api.Exposure(server.ID));
  let showAll = $state(false);
  $effect(() => {
    if (server.state === 'online' && !L.st.data && !L.st.busy) void L.load();
  });
  const v = $derived(L.st.data);
  const hidden = $derived((v?.ports ?? []).filter((p) => p.verdict === 'local' || p.verdict === 'internal').length);
  const rows = $derived((v?.ports ?? []).filter((p) => showAll || (p.verdict !== 'local' && p.verdict !== 'internal')));

  const verdict: Record<string, { cls: string; label: string }> = {
    open: { cls: 'rose', label: 'виден из интернета' },
    limited: { cls: 'amber', label: 'только с одного адреса' },
    unknown: { cls: 'amber', label: 'не удалось понять' },
    closed: { cls: 'mint', label: 'закрыт фаерволом' },
    internal: { cls: 'dim', label: 'внутренняя сеть' },
    local: { cls: 'dim', label: 'только сам сервер' },
  };
  function fwLine(v: desktop.ExposureView): string {
    if (!v.active) return 'Фаервол выключен';
    const name = v.firewall === 'ufw' ? 'ufw' : v.firewall === 'firewalld' ? 'firewalld' : 'iptables/nftables';
    const pol = v.policy === 'allow' ? 'по умолчанию всё пропускает' : v.policy ? 'по умолчанию входящие запрещены' : '';
    return `Фаервол ${name} включён${pol ? ', ' + pol : ''}`;
  }
  function close(p: desktop.ExposedPort) {
    openPlaybook('firewall-close-port', { port: String(p.port), proto: p.proto });
  }
</script>

{#if server.state !== 'online'}
  <Waiting {server} text="Порты и правила фаервола читаются с подключённого сервера." />
{:else}
  <div class="fade-in">
    <SecHead title="Что видно из интернета" sub="Каждый порт, который слушает программа на сервере, сверяется с правилами фаервола. Красное — это двери, в которые может постучаться кто угодно." busy={L.st.busy} at={v?.at as any} onrefresh={L.load} />
    {#if L.st.error}<p class="bad">{L.st.error}</p>{/if}
    {#if v}
      <div class="card fw" class:off={!v.active}>
        <div class="row" style="align-items:center;gap:14px;flex-wrap:wrap">
          <div class="grow">
            <b>{fwLine(v)}</b>
            <div class="muted small">
              {#if v.danger}<b class="bad">Открыто то, что не должно быть видно: {v.danger}</b> · {/if}
              {#if v.open}Видно из интернета, кроме SSH и сайта: <b class:warn={v.open > 0}>{v.open}</b>{:else}<span class="ok">Снаружи видны только SSH и сайт</span>{/if}
            </div>
          </div>
          {#if !v.active}<button class="btn primary sm" onclick={() => openPlaybook('firewall')}><ShieldPlus size={14} /> Включить фаервол</button>{/if}
        </div>
        {#if v.note}<p class="muted small" style="margin-top:8px">{v.note}</p>{/if}
      </div>
      <div class="card" style="overflow-x:auto">
        <table class="table compact">
          <thead><tr><th>Порт</th><th>Программа</th><th>Слушает</th><th>Итог</th><th></th></tr></thead>
          <tbody>
            {#each rows as p}
              {@const vd = verdict[p.verdict] ?? verdict.unknown}
              <tr class:danger={p.risk === 'danger'}>
                <td class="mono nowrap"><b>{p.port}</b><span class="muted">/{p.proto}</span>{#if p.ssh} <span class="pill accent">SSH</span>{/if}</td>
                <td class="mono accent">{p.process || '—'}</td>
                <td class="mono muted">{p.addr}</td>
                <td>
                  <span class="pill {p.risk === 'expected' ? 'sky' : p.risk === 'danger' ? 'solid-rose' : vd.cls}">{p.risk === 'expected' ? 'открыт намеренно' : vd.label}</span>
                  <div class="muted small">{p.reason}</div>
                  {#if p.note}<div class="small" class:bad={p.risk === 'danger'} class:muted={p.risk !== 'danger'}>{p.note}</div>{/if}
                </td>
                <td class="nowrap" style="text-align:right">
                  {#if p.can_close}
                    <button class="btn sm" onclick={() => close(p)} title="Добавит запрет в фаервол. Если не подтвердить, что всё работает, правило снимется само"><Lock size={13} /> Закрыть</button>
                  {:else if p.docker}
                    <span class="muted small" title="Docker пишет свои правила в обход ufw. Чтобы закрыть порт, опубликуйте его только на 127.0.0.1 (например, 127.0.0.1:{p.port}:{p.port} в docker-compose)">как закрыть?</span>
                  {/if}
                </td>
              </tr>
            {:else}
              <tr><td class="muted" colspan="5">Ни один порт не слушает внешний адрес.</td></tr>
            {/each}
          </tbody>
        </table>
        {#if hidden}
          <button class="link muted small" style="margin-top:8px" onclick={() => (showAll = !showAll)}>{showAll ? 'Скрыть' : 'Показать'} порты, которые видит только сам сервер ({hidden})</button>
        {/if}
      </div>
    {:else if L.st.busy}
      <div class="empty"><div class="pulse muted">Сверяю порты с фаерволом…</div></div>
    {/if}
  </div>
{/if}

<style>
  .small {
    font-size: 12px;
  }
  .nowrap {
    white-space: nowrap;
  }
  .fw.off {
    border-color: var(--rose);
    background: var(--rose-bg);
  }
  .link {
    padding: 0;
  }
  tr.danger td {
    background: var(--rose-bg);
  }
  .link:hover {
    color: var(--accent);
  }
</style>
