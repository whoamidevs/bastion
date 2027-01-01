<script lang="ts">
  import type { desktop } from '../../wailsjs/go/models';
  import { app, toast, errText } from '../lib/state.svelte';
  import { api } from '../lib/events';
  import { time } from '../lib/format';
  import { RefreshCw, Laptop, Server, Shield, Shuffle, ArrowRight, Globe, ChevronRight } from 'lucide-svelte';
  import Flag, { countryName } from './Flag.svelte';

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
  const isOnion = $derived(/\.onion$/i.test(server.Host ?? ''));
  type Relay = { role: string; nick?: string; ip?: string; country?: string };
  const circuit = $derived((info?.circuit ?? []) as Relay[]);
  const roleName: Record<string, string> = { guard: 'вход', middle: 'середина', exit: 'выход', rend: 'точка встречи' };

  // The whole path as countries: you → Tor relays → server.
  const strip = $derived.by(() => {
    if (!info) return [];
    const out: { cc?: string; label: string; what: string }[] = [];
    out.push({ cc: info.local_cc, label: info.local_hidden ? 'скрыто' : countryName(info.local_cc) || '?', what: 'вы' });
    if (circuit.length) {
      for (const r of circuit) out.push({ cc: r.country, label: countryName(r.country) || '?', what: `Tor: ${roleName[r.role] ?? r.role}` });
    } else if (viaTor && info.seen_cc) {
      out.push({ cc: info.seen_cc, label: countryName(info.seen_cc), what: 'выход Tor' });
    }
    out.push({ cc: info.server_cc, label: countryName(info.server_cc) || (isOnion ? '.onion' : '?'), what: 'сервер' });
    return out.some((x) => x.cc) ? out : [];
  });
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
      {#if info?.local_hidden}
        <span class="mono addr">скрыт</span>
        <span class="note">режим «Только через Tor»: Bastion Terminal не узнаёт ваш адрес, чтобы не выходить в сеть мимо Tor</span>
      {:else}
        <span class="mono addr"><Flag cc={info?.local_cc} /> {info?.local_ip ?? (info?.local_err ? '—' : '…')}</span>
        {#if info?.local_cc}<span class="note country">{countryName(info.local_cc)}</span>{/if}
        <span class="note">{info?.local_err ? info.local_err : 'ваш настоящий адрес в интернете'}</span>
      {/if}
    </div>
    {#each (info?.hops ?? []).filter((h: any) => h.kind !== 'you' && h.kind !== 'server') as h}
      <ArrowRight size={16} class="arrow" />
      <div class="node hop" class:tor={h.kind === 'tor'}>
        {#if h.kind === 'tor'}<Shield size={18} />{:else}<Shuffle size={18} />{/if}
        <b>{h.label}</b>
        <span class="mono addr">{h.addr ?? ''}</span>
        {#if h.kind === 'tor' && circuit.length}
          <ul class="relays">
            {#each circuit as r}
              <li title={`узел ${r.nick ?? ''}, адрес ${r.ip ?? 'неизвестен'}`}>
                <span class="role">{roleName[r.role] ?? r.role}</span>
                <Flag cc={r.country} />
                <span class="cn">{countryName(r.country) || 'страна неизвестна'}</span>
              </li>
            {/each}
          </ul>
          <span class="note">{isOnion ? 'До .onion-сервера идут две цепочки Tor, они сходятся в точке встречи. Ваш адрес серверу не виден.' : 'Сервер видит только выходной узел.'}</span>
        {:else}
          <span class="note">{h.note ?? ''}</span>
          {#if h.kind === 'tor' && info?.circuit_note}<span class="note hint">{info.circuit_note}</span>{/if}
        {/if}
      </div>
    {/each}
    {#if viaTor}
      <ArrowRight size={16} class="arrow" />
      <div class="node exit">
        <Globe size={18} />
        <b>Выход из Tor (проверка)</b>
        <span class="mono addr"><Flag cc={info?.exit_cc} /> {info?.exit_ip ?? (info?.exit_err ? '—' : '…')}</span>
        <span class="note">
          {#if info?.is_tor === true}check.torproject.org подтверждает: это сеть Tor. К серверу Tor ведёт отдельную цепочку, поэтому сервер может видеть другой выходной адрес{:else if info?.is_tor === false}check.torproject.org: это не Tor!{:else if info?.exit_err}{info.exit_err}{:else}проверяю через check.torproject.org…{/if}
        </span>
      </div>
    {/if}
    <ArrowRight size={16} class="arrow" />
    <div class="node srv">
      <Server size={18} />
      <b>{server.Name}</b>
      <span class="mono addr"><Flag cc={info?.server_cc} /> {server.Host}:{server.Port}</span>
      {#if info?.server_cc}<span class="note country">{countryName(info.server_cc)}</span>{:else if isOnion}<span class="note country">скрытый сервис Tor — страна неизвестна</span>{/if}
      <span class="note">сервер видит вас как <b class="mono">{#if info?.seen_cc}<Flag cc={info.seen_cc} size={12} /> {/if}{info?.seen_ip ?? (info?.seen_err ? '—' : '…')}</b></span>
    </div>
  </div>

  {#if strip.length}
    <div class="strip" title={info?.geo_source === 'tor' ? 'Страны по базе самого Tor — без внешних запросов' : 'Страны по данным country.is'}>
      {#each strip as x, i}
        {#if i > 0}<ChevronRight size={13} class="sep" />{/if}
        <span class="step"><Flag cc={x.cc} size={13} /><span class="cn">{x.label}</span><span class="what">{x.what}</span></span>
      {/each}
    </div>
  {/if}

  {#if !info}
    <p class="muted small">Проверяю адреса: что видит сервер и каким путём идёт соединение…</p>
  {:else if info.seen_tor === false}
    <p class="bad small">⚠ Сервер видит адрес {info.seen_ip}, которого нет среди выходных узлов Tor: соединение могло пойти в обход Tor.{#if app.info?.settings?.TorOnly} Соединение разорвано.{/if}</p>
  {:else if info.leak}
    <p class="bad small">⚠ Сервер видит ваш настоящий адрес, хотя маршрут не прямой. Что-то идёт в обход прокси. Отключитесь и проверьте настройки маршрута.</p>
  {:else if viaTor && info.seen_ip && !seenIsLocal}
    <p class="ok small">✔ Сервер видит адрес выходного узла Tor, а не ваш{#if info.seen_tor === true} — сверено со списком выходов Tor{/if}. Ваш настоящий адрес серверу не известен.</p>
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
  .note.hint {
    margin-top: 4px;
    color: var(--text-4, var(--text-3));
  }
  .relays {
    list-style: none;
    margin: 4px 0 2px;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .relays li {
    display: grid;
    grid-template-columns: 64px auto minmax(0, 1fr);
    align-items: center;
    gap: 6px;
    font-size: 12px;
    min-width: 0;
  }
  .relays .role {
    color: var(--text-3);
    font-size: 11px;
  }
  .relays .cn {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .note.country {
    color: var(--text-2);
  }
  .strip {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 4px 6px;
    margin-top: 12px;
    padding: 8px 10px;
    border-radius: var(--radius);
    background: var(--bg-2);
    border: 1px solid var(--border);
  }
  .strip :global(.sep) {
    color: var(--text-4, var(--text-3));
  }
  .strip .step {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    font-size: 12px;
  }
  .strip .what {
    color: var(--text-3);
    font-size: 11px;
  }
  .dim.small {
    margin-top: 4px;
  }
</style>
