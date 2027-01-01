<script lang="ts">
  // A small Bastion window in the current look. It shows what the choices of
  // the first setup change: the colours and the way to the server.
  import { Shield, Laptop, Server, Globe, EyeOff, Eye } from 'lucide-svelte';
  let { tor }: { tor: boolean } = $props();
  const servers = [
    { name: 'Мой сайт', host: 'root@203.0.113.10', score: 92, on: true },
    { name: 'Бот', host: 'bot@203.0.113.24', score: 74, on: false },
    { name: 'Архив', host: 'root@198.51.100.7', score: 88, on: false },
  ];
</script>

<div class="win" aria-hidden="true">
  <div class="side">
    <div class="brand"><Shield size={15} strokeWidth={2.4} /> Bastion Terminal</div>
    {#each servers as s, i}
      <div class="item" class:active={i === 0}>
        <span class="status" class:on={s.on}></span>
        <span class="meta"><b>{s.name}</b><span>{s.host}</span></span>
        <span class="score" class:mid={s.score < 80}>{s.score}</span>
      </div>
    {/each}
  </div>
  <div class="page">
    <div class="top">
      <b>Мой сайт</b>
      <span class="pill mint">подключён</span>
      <span class="go">Терминал</span>
    </div>
    <div class="box">
      <div class="cap">Как вы подключены</div>
      <div class="path">
        <span class="node"><Laptop size={17} />Вы</span>
        {#if tor}
          {#each ['вход', 'середина', 'выход'] as r (r)}
            <span class="wire tor"></span>
            <span class="node tor"><Shield size={17} />{r}</span>
          {/each}
          <span class="wire tor"></span>
        {:else}
          <span class="wire"></span>
        {/if}
        <span class="node"><Server size={17} />Сервер</span>
      </div>
      <div class="sees" class:tor>
        {#if tor}<EyeOff size={14} /> Сервер видит адрес узла Tor, а не ваш{:else}<Eye size={14} /> Сервер видит ваш адрес{/if}
      </div>
    </div>
    <div class="two">
      <div class="box ring">
        <svg viewBox="0 0 64 64" width="64" height="64">
          <circle cx="32" cy="32" r="27" fill="none" stroke="var(--bg-3)" stroke-width="6" />
          <circle cx="32" cy="32" r="27" fill="none" stroke="var(--mint)" stroke-width="6" stroke-linecap="round" stroke-dasharray="156 170" transform="rotate(-90 32 32)" />
          <text x="32" y="38" text-anchor="middle">92</text>
        </svg>
        <span><b>Защита</b>Серьёзных проблем нет</span>
      </div>
      <div class="box load">
        {#each [['Процессор', 18], ['Память', 46], ['Диск', 63]] as [n, v]}
          <span>{n}<em>{v}%</em><i><u style="width:{v}%"></u></i></span>
        {/each}
      </div>
    </div>
    <div class="box term"><Globe size={13} /><code>root@my-site:~# uptime</code></div>
  </div>
</div>

<style>
  .win {
    width: 100%;
    max-width: 660px;
    display: grid;
    grid-template-columns: 190px minmax(0, 1fr);
    border: 1px solid var(--border-strong);
    border-radius: 14px;
    overflow: hidden;
    background: var(--bg);
    box-shadow: var(--shadow);
    font-size: 12px;
  }
  .side {
    background: var(--bg-1);
    border-right: 1px solid var(--border);
    padding: 14px 8px;
    display: flex;
    flex-direction: column;
    gap: 3px;
  }
  .brand {
    display: flex;
    align-items: center;
    gap: 7px;
    font-weight: 700;
    font-size: 13px;
    padding: 0 8px 12px;
  }
  .brand > :global(svg) {
    color: var(--accent);
  }
  .item {
    display: grid;
    grid-template-columns: 7px minmax(0, 1fr) auto;
    align-items: center;
    gap: 8px;
    padding: 7px 8px;
    border-radius: 6px;
  }
  .item.active {
    background: var(--bg-3);
    box-shadow: inset 2px 0 0 var(--accent);
  }
  .status {
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: var(--text-4);
  }
  .status.on {
    background: var(--mint);
  }
  .meta {
    display: grid;
    min-width: 0;
  }
  .meta span {
    color: var(--text-3);
    font-size: 10.5px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .score {
    font-family: var(--font-mono);
    font-size: 10.5px;
    font-weight: 700;
    padding: 1px 5px;
    border-radius: 5px;
    color: var(--mint);
    background: var(--mint-bg);
  }
  .score.mid {
    color: var(--amber);
    background: var(--amber-bg);
  }
  .page {
    padding: 14px;
    display: grid;
    gap: 10px;
    min-width: 0;
  }
  .top {
    display: flex;
    align-items: center;
    gap: 9px;
  }
  .top b {
    font-size: 15px;
  }
  .go {
    margin-left: auto;
    padding: 5px 11px;
    border-radius: 6px;
    font-weight: 600;
    background: var(--accent);
    color: var(--accent-ink);
  }
  .box {
    border: 1px solid var(--border);
    border-radius: 9px;
    background: var(--bg-1);
    padding: 12px;
    min-width: 0;
  }
  .cap {
    color: var(--text-2);
    font-weight: 600;
    margin-bottom: 12px;
  }
  .path {
    display: flex;
    align-items: flex-start;
  }
  .node {
    flex: none;
    display: grid;
    justify-items: center;
    gap: 4px;
    width: 50px;
    font-size: 10.5px;
    color: var(--text-2);
  }
  .node.tor {
    color: var(--violet);
    animation: fade-in 0.25s var(--ease);
  }
  .wire {
    flex: 1;
    height: 2px;
    margin-top: 8px;
    border-radius: 2px;
    background: var(--border-strong);
  }
  .wire.tor {
    background: var(--violet);
  }
  .sees {
    display: flex;
    align-items: center;
    gap: 6px;
    margin-top: 12px;
    color: var(--text-3);
  }
  .sees.tor {
    color: var(--violet);
  }
  .two {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 10px;
  }
  .ring {
    display: flex;
    align-items: center;
    gap: 12px;
  }
  .ring svg {
    flex: none;
    width: 58px;
  }
  .ring text {
    font-size: 18px;
    font-weight: 700;
    fill: var(--text);
  }
  .ring span {
    display: grid;
    color: var(--text-3);
  }
  .ring b {
    color: var(--text);
  }
  .load {
    display: grid;
    gap: 7px;
  }
  .load span {
    display: grid;
    grid-template-columns: 1fr auto;
    gap: 3px;
    color: var(--text-3);
    font-size: 11px;
  }
  .load em {
    font-style: normal;
    color: var(--text);
  }
  .load i {
    grid-column: 1 / -1;
    height: 4px;
    border-radius: 2px;
    background: var(--bg-3);
  }
  .load u {
    display: block;
    height: 100%;
    border-radius: 2px;
    background: var(--accent);
  }
  .term {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 9px 12px;
    color: var(--text-3);
  }
  .term code {
    font-size: 11.5px;
    color: var(--text-2);
  }
  /* A narrow window: only the part that the choices change. */
  @media (max-width: 1200px) {
    .win {
      grid-template-columns: minmax(0, 1fr);
      max-width: 480px;
    }
    .side,
    .load {
      display: none;
    }
    .two {
      grid-template-columns: 1fr;
    }
  }
</style>
