<script lang="ts">
  import type { desktop } from '../../wailsjs/go/models';
  import { app, toast, errText } from '../lib/state.svelte';
  import { api } from '../lib/events';
  import { time } from '../lib/format';
  import { RefreshCw, Laptop, Server, Shield, Shuffle, ArrowRight, Globe } from 'lucide-svelte';

  let { server }: { server: desktop.ServerView } = $props();
  const info = $derived(app.routes[server.ID] ?? (server as any).route_info ?? null);
  let busy = $state(false);

  async function refresh() {
    busy = true;
    try {
      await api.RefreshRoute(server.ID);
    } catch (e) {
      toast('error', errText(e));
    } finally {
      setTimeout(() => (busy = false), 1500);
    }
  }

  const viaTor = $derived(server.uses_tor);
  const seenIsLocal = $derived(!!info?.seen_ip && !!info?.local_ip && info.seen_ip === info.local_ip);
</script>

<div class="card route fade-in" class:leak={info?.leak}>
  <div class="head">
    <h3>Как вы подключены</h3>
    <button class="btn ghost sm" onclick={refresh} disabled={busy} title="Проверить адреса заново"><RefreshCw size={13} /> проверить</button>
  </div>

  <div class="path">
    <div class="node you">
      <Laptop size={18} />
      <b>Ваш компьютер</b>
      <span class="mono addr">{info?.local_ip ?? (info?.local_err ? '—' : '…')}</span>
      <span class="note">{info?.local_err ? info.local_err : 'ваш настоящий адрес в интернете'}</span>
    </div>
    {#each (info?.hops ?? []).filter((h: any) => h.kind !== 'you' && h.kind !== 'server') as h}
      <ArrowRight size={16} class="arrow" />
      <div class="node hop" class:tor={h.kind === 'tor'}>
        {#if h.kind === 'tor'}<Shield size={18} />{:else}<Shuffle size={18} />{/if}
        <b>{h.label}</b>
        <span class="mono addr">{h.addr ?? ''}</span>
        <span class="note">{h.note ?? ''}</span>
      </div>
    {/each}
    {#if viaTor}
      <ArrowRight size={16} class="arrow" />
      <div class="node exit">
        <Globe size={18} />
        <b>Выход из Tor (проверка)</b>
        <span class="mono addr">{info?.exit_ip ?? (info?.exit_err ? '—' : '…')}</span>
        <span class="note">
          {#if info?.is_tor === true}check.torproject.org подтверждает: это сеть Tor. К серверу Tor ведёт отдельную цепочку, поэтому сервер может видеть другой выходной адрес{:else if info?.is_tor === false}check.torproject.org: это не Tor!{:else if info?.exit_err}{info.exit_err}{:else}проверяю через check.torproject.org…{/if}
        </span>
      </div>
    {/if}
    <ArrowRight size={16} class="arrow" />
    <div class="node srv">
      <Server size={18} />
      <b>{server.Name}</b>
      <span class="mono addr">{server.Host}:{server.Port}</span>
      <span class="note">сервер видит вас как <b class="mono">{info?.seen_ip ?? (info?.seen_err ? '—' : '…')}</b></span>
    </div>
  </div>

  {#if !info}
    <p class="muted small">Проверяю адреса: что видит сервер и каким путём идёт соединение…</p>
  {:else if info.leak}
    <p class="bad small">⚠ Сервер видит ваш настоящий адрес, хотя маршрут не прямой. Что-то идёт в обход прокси. Отключитесь и проверьте настройки маршрута.</p>
  {:else if viaTor && info.seen_ip && !seenIsLocal}
    <p class="ok small">✔ Сервер видит адрес выходного узла Tor, а не ваш. Ваш настоящий адрес серверу не известен.</p>
  {:else if server.route_kind === 'direct' && info.seen_ip}
    <p class="muted small">Подключение прямое: сервер видит ваш настоящий адрес. Это нормально для прямого маршрута.</p>
  {:else if info.seen_ip && !seenIsLocal}
    <p class="ok small">✔ Сервер видит адрес прокси, а не ваш.</p>
  {/if}
  {#if info?.checked_at}<p class="dim small">проверено {time(info.checked_at)}</p>{/if}
</div>

<style>
  .route.leak {
    border-color: var(--rose);
  }
  .head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    margin-bottom: 10px;
  }
  .head h3 {
    margin-bottom: 0;
  }
  .path {
    display: flex;
    align-items: stretch;
    gap: 8px;
    flex-wrap: wrap;
  }
  .path :global(.arrow) {
    align-self: center;
    color: var(--text-4);
    flex: none;
  }
  .node {
    flex: 1 1 180px;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 3px;
    padding: 10px 12px;
    border-radius: var(--radius);
    background: var(--bg-2);
    border: 1px solid var(--border);
  }
  .node :global(svg) {
    color: var(--text-3);
    margin-bottom: 2px;
  }
  .node.tor,
  .node.exit {
    border-color: var(--violet-bg);
    background: var(--violet-bg);
  }
  .node.tor :global(svg),
  .node.exit :global(svg) {
    color: var(--violet);
  }
  .node.srv :global(svg) {
    color: var(--accent);
  }
  .addr {
    font-size: 12.5px;
    overflow-wrap: anywhere;
  }
  .note {
    font-size: 11.5px;
    color: var(--text-3);
    overflow-wrap: anywhere;
  }
  .small {
    font-size: 12px;
    margin-top: 10px;
  }
  .dim.small {
    margin-top: 4px;
  }
</style>
