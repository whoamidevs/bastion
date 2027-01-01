<script lang="ts">
  import type { desktop } from '../../wailsjs/go/models';
  import { api } from '../lib/events';
  import { app, toast, errText } from '../lib/state.svelte';
  import { mod, isMac } from '../lib/platform';
  import { terms, tabsOf, newTab, attach, detach, refit, restart, closeTab, prune, rename, focus, send, textOf, copy, paste, clear, setFont, applyLook, find, endFind, saveSnippets, type Snippet } from '../lib/terminals.svelte';
  import Waiting from '../components/Waiting.svelte';
  import { Plus, X, Search, Copy, ClipboardPaste, Eraser, AArrowDown, AArrowUp, Download, ListChecks, Play, CornerDownLeft, Trash2, ChevronUp, ChevronDown, CaseSensitive, RotateCcw } from 'lucide-svelte';
  import { onMount, tick, untrack } from 'svelte';

  let { server }: { server: desktop.ServerView } = $props();

  let host = $state<HTMLDivElement | null>(null);
  let query = $state('');
  let matchCase = $state(false);
  let searchInput = $state<HTMLInputElement | null>(null);
  let menu = $state(false);
  let draft = $state<Snippet>({ name: '', cmd: '' });
  let adding = $state(false);
  let renaming = $state<{ key: string; title: string } | null>(null);
  let closing = $state('');
  let closingTimer: ReturnType<typeof setTimeout> | undefined;

  const online = $derived(server.state === 'online');
  const tabs = $derived(tabsOf(server.ID));
  const activeKey = $derived(terms.active[server.ID] ?? '');
  const active = $derived(tabs.find((t) => t.key === activeKey));
  // ⌘ on macOS, Ctrl+Shift elsewhere: plain Ctrl+letter belongs to the shell.
  const hk = isMac ? mod : 'Ctrl+Shift+';

  // Ready-made commands in plain words; `docker` ones only where Docker is.
  const builtin = $derived<Snippet[]>([
    { name: 'Сколько места на дисках', cmd: 'df -h' },
    { name: 'Что занимает место в этой папке', cmd: 'du -sh ./* 2>/dev/null | sort -h | tail -n 20' },
    { name: 'Сколько памяти свободно', cmd: 'free -h' },
    { name: 'Какие программы едят больше всего памяти', cmd: 'ps aux --sort=-%mem | head -n 15' },
    { name: 'Нагрузка вживую (выход — q)', cmd: 'top' },
    { name: 'Какие порты открыты и кем', cmd: 'ss -tulpn' },
    { name: 'Какие службы не запустились', cmd: 'systemctl --failed' },
    { name: 'Журнал системы вживую (выход — Ctrl+C)', cmd: 'journalctl -f' },
    { name: 'Кто и когда заходил на сервер', cmd: 'last -n 20' },
    ...(server.Env?.Docker ? [{ name: 'Контейнеры Docker', cmd: 'docker ps' }, { name: 'Сколько места занял Docker', cmd: 'docker system df' }] : []),
  ]);

  onMount(() => {
    prune(app.servers.map((s) => s.ID));
    if (online && tabsOf(server.ID).length === 0) newTab(server.ID);
  });

  // Show the active session in the host element; it connects on first show.
  $effect(() => {
    const key = activeKey;
    const el = host;
    if (el && key) untrack(() => void attach(key, el));
    else el?.replaceChildren();
    return () => {
      if (key) untrack(() => detach(key));
    };
  });
  $effect(() => {
    void [app.theme, app.look.dark, app.look.light, app.look.accent];
    void terms.fontSize;
    untrack(applyLook);
  });
  $effect(() => {
    const el = host;
    if (!el) return;
    let frame = 0;
    // At most one fit per drawn frame while the window edge is dragged.
    const ro = new ResizeObserver(() => {
      cancelAnimationFrame(frame);
      frame = requestAnimationFrame(() => activeKey && refit(activeKey));
    });
    ro.observe(el);
    return () => {
      cancelAnimationFrame(frame);
      ro.disconnect();
    };
  });
  // The search bar changes the terminal's height.
  $effect(() => {
    void terms.searching;
    const key = activeKey;
    if (!key) return;
    void tick().then(() => {
      refit(key);
      if (terms.searching) searchInput?.select();
    });
  });
  $effect(() => {
    if (terms.searching && activeKey) find(activeKey, query, false, matchCase);
  });

  function select(key: string) {
    terms.active[server.ID] = key;
    if (terms.searching) endFind(key);
  }
  function askClose(key: string, exited: string) {
    clearTimeout(closingTimer);
    if (exited || closing === key) {
      closing = '';
      closeTab(key);
      return;
    }
    // A running session may be in the middle of something: ask once more.
    closing = key;
    closingTimer = setTimeout(() => (closing = ''), 3000);
  }
  function startRename(key: string, title: string) {
    renaming = { key, title };
    void tick().then(() => (document.getElementById('term-rename') as HTMLInputElement | null)?.select());
  }
  function endRename(save: boolean) {
    if (renaming && save) rename(renaming.key, renaming.title);
    const key = renaming?.key;
    renaming = null;
    if (key) focus(key);
  }

  function renameKey(e: KeyboardEvent) {
    if (e.key !== 'Enter' && e.key !== 'Escape') return;
    // Swallow the key: focus goes back to the terminal, which must not get it.
    e.preventDefault();
    e.stopPropagation();
    endRename(e.key === 'Enter');
  }
  function searchKey(e: KeyboardEvent) {
    if (e.key === 'Enter') {
      e.preventDefault();
      find(activeKey, query, e.shiftKey, matchCase);
    } else if (e.key === 'Escape') {
      e.preventDefault();
      endFind(activeKey);
    }
  }

  function use(s: Snippet, run: boolean) {
    menu = false;
    if (activeKey) send(activeKey, s.cmd, run);
  }
  function addSnippet() {
    const name = draft.name.trim();
    const cmd = draft.cmd.trim();
    if (!cmd) return;
    saveSnippets([...terms.snippets, { name: name || cmd, cmd }]);
    draft = { name: '', cmd: '' };
    adding = false;
  }
  function removeSnippet(i: number) {
    saveSnippets(terms.snippets.filter((_, at) => at !== i));
  }

  async function save() {
    if (!activeKey) return;
    const text = textOf(activeKey);
    if (!text) {
      toast('info', 'Сохранять пока нечего.');
      return;
    }
    try {
      const path = await api.SaveTerminalText(server.ID, text);
      if (path) toast('ok', `Вывод сохранён: ${path}`, 7000);
    } catch (e) {
      toast('error', errText(e), 9000);
    }
  }

  const route = $derived(server.uses_tor ? 'через Tor' : server.route_kind === 'direct' ? 'напрямую' : 'через ' + server.route_string);
</script>

<svelte:window onmousedown={(e) => { if (menu && !(e.target as HTMLElement).closest('.cmds')) menu = false; }} />

{#if !online && tabs.length === 0}
  <div style="padding:18px 22px"><Waiting {server} text="Терминал откроется, когда сервер будет подключён." /></div>
{:else}
  <div class="termwrap">
    <div class="bar">
      <div class="tabs">
        {#each tabs as t, i (t.key)}
          <div class="ttab" class:active={t.key === activeKey} class:dead={!!t.exited}>
            {#if renaming?.key === t.key}
              <input id="term-rename" type="text" bind:value={renaming.title} maxlength="40" onkeydown={renameKey} onblur={() => endRename(true)} />
            {:else}
              <button class="tname" title={`${t.title}${t.exited ? ' — сеанс завершён' : ''}\nДвойной щелчок — переименовать${i < 9 ? ` · ${hk}${i + 1}` : ''}`} onclick={() => select(t.key)} ondblclick={() => startRename(t.key, t.title)}>{t.title}</button>
            {/if}
            <button class="tx" class:sure={closing === t.key} title={closing === t.key ? 'Нажмите ещё раз: сеанс работает и будет прерван' : 'Закрыть вкладку'} onclick={() => askClose(t.key, t.exited)}>{#if closing === t.key}закрыть?{:else}<X size={12} />{/if}</button>
          </div>
        {/each}
        <button class="btn sm ghost icon" title={`Новая вкладка · ${hk}T`} onclick={() => newTab(server.ID)} disabled={!online}><Plus size={14} /></button>
      </div>
      <div class="tools">
        <div class="cmds">
          <button class="btn sm ghost" class:active={menu} title="Готовые и свои команды" onclick={() => (menu = !menu)} disabled={!active}><ListChecks size={14} /> команды</button>
          {#if menu}
            <div class="pop">
              {#if terms.snippets.length}
                <div class="ptitle">Мои</div>
                {#each terms.snippets as s, i}
                  <div class="snip">
                    <button class="sname" title="Вставить в строку, не запуская" onclick={() => use(s, false)}><b>{s.name}</b>{#if s.name !== s.cmd}<span class="mono">{s.cmd}</span>{/if}</button>
                    <button class="sbtn" title="Выполнить сразу" onclick={() => use(s, true)}><Play size={12} /></button>
                    <button class="sbtn" title="Удалить из списка" onclick={() => removeSnippet(i)}><Trash2 size={12} /></button>
                  </div>
                {/each}
              {/if}
              <div class="ptitle">Готовые</div>
              {#each builtin as s}
                <div class="snip">
                  <button class="sname" title="Вставить в строку, не запуская" onclick={() => use(s, false)}><b>{s.name}</b><span class="mono">{s.cmd}</span></button>
                  <button class="sbtn" title="Выполнить сразу" onclick={() => use(s, true)}><Play size={12} /></button>
                </div>
              {/each}
              <div class="padd">
                {#if adding}
                  <input type="text" placeholder="Как назвать (необязательно)" bind:value={draft.name} />
                  <input class="mono" type="text" placeholder="Команда" spellcheck="false" autocomplete="off" bind:value={draft.cmd} onkeydown={(e) => e.key === 'Enter' && addSnippet()} />
                  <div class="row" style="justify-content:flex-end;gap:6px"><button class="btn sm" onclick={() => (adding = false)}>Отмена</button><button class="btn sm primary" onclick={addSnippet} disabled={!draft.cmd.trim()}>Сохранить</button></div>
                {:else}
                  <button class="btn sm ghost" onclick={() => (adding = true)}><Plus size={13} /> своя команда</button>
                  <span class="muted hint"><CornerDownLeft size={11} /> щелчок вставляет в строку, <Play size={11} /> — запускает</span>
                {/if}
              </div>
            </div>
          {/if}
        </div>
        <button class="btn sm ghost icon" class:active={terms.searching} title={`Поиск по выводу · ${hk}F`} onclick={() => (terms.searching ? endFind(activeKey) : (terms.searching = true))} disabled={!active}><Search size={14} /></button>
        <button class="btn sm ghost icon" title={`Скопировать выделенное, а если ничего не выделено — весь вывод${isMac ? '' : ' · Ctrl+Shift+C'}`} onclick={() => copy(activeKey)} disabled={!active}><Copy size={14} /></button>
        <button class="btn sm ghost icon" title={`Вставить из буфера обмена · ${isMac ? '⌘V' : 'Ctrl+Shift+V'}`} onclick={() => paste(activeKey)} disabled={!active || !!active.exited}><ClipboardPaste size={14} /></button>
        <button class="btn sm ghost icon" title="Очистить экран и историю вывода" onclick={() => clear(activeKey)} disabled={!active}><Eraser size={14} /></button>
        <button class="btn sm ghost icon" title={`Мельче шрифт · ${hk}−`} onclick={() => setFont(terms.fontSize - 1)}><AArrowDown size={15} /></button>
        <button class="btn sm ghost icon" title={`Крупнее шрифт · ${hk}+`} onclick={() => setFont(terms.fontSize + 1)}><AArrowUp size={15} /></button>
        <button class="btn sm ghost icon" title="Сохранить весь вывод в файл" onclick={save} disabled={!active}><Download size={14} /></button>
      </div>
    </div>

    {#if terms.searching && active}
      <div class="find">
        <Search size={13} />
        <input bind:this={searchInput} type="text" placeholder="Найти в выводе" spellcheck="false" autocomplete="off" bind:value={query} onkeydown={searchKey} />
        <span class="muted count">{query ? (terms.found.count ? `${terms.found.index + 1} из ${terms.found.count}` : 'не найдено') : ''}</span>
        <button class="btn sm ghost icon" class:active={matchCase} title="Различать большие и маленькие буквы" onclick={() => (matchCase = !matchCase)}><CaseSensitive size={15} /></button>
        <button class="btn sm ghost icon" title="Предыдущее · Shift+Enter" onclick={() => find(activeKey, query, true, matchCase)} disabled={!query}><ChevronUp size={14} /></button>
        <button class="btn sm ghost icon" title="Следующее · Enter" onclick={() => find(activeKey, query, false, matchCase)} disabled={!query}><ChevronDown size={14} /></button>
        <button class="btn sm ghost icon" title="Закрыть поиск · Esc" onclick={() => endFind(activeKey)}><X size={14} /></button>
      </div>
    {/if}

    {#if active?.exited}
      <div class="ended">
        <span>Сеанс завершён{active.exited !== 'сеанс завершён' ? `: ${active.exited}` : ''}. Вывод выше можно читать, копировать и сохранять.</span>
        <button class="btn sm" onclick={() => restart(activeKey)} disabled={!online} title={online ? '' : 'Сначала подключитесь к серверу'}><RotateCcw size={13} /> Открыть заново</button>
      </div>
    {/if}

    {#if tabs.length === 0}
      <div class="none"><p class="muted">Все вкладки терминала закрыты.</p><button class="btn primary" onclick={() => newTab(server.ID)} disabled={!online}><Plus size={14} /> Открыть терминал</button></div>
    {/if}
    <div class="term" class:hidden={tabs.length === 0} bind:this={host}></div>
    <div class="foot muted">
      <span>{route} · {server.User}@{server.Host}</span>
      <span>Сеансы продолжают работать, когда вы уходите на другую вкладку или сервер.</span>
    </div>
  </div>
{/if}

<style>
  .termwrap {
    display: flex;
    flex-direction: column;
    height: 100%;
    background: var(--bg);
  }
  .bar {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 5px 10px 5px 12px;
    border-bottom: 1px solid var(--border);
  }
  .tabs {
    display: flex;
    align-items: center;
    gap: 4px;
    flex: 1;
    min-width: 0;
    overflow-x: auto;
    scrollbar-width: none;
  }
  .tabs::-webkit-scrollbar {
    display: none;
  }
  .ttab {
    display: flex;
    align-items: center;
    flex: none;
    max-width: 240px;
    border: 1px solid transparent;
    border-radius: var(--radius-s);
    color: var(--text-3);
  }
  .ttab:hover {
    background: var(--bg-hover);
    color: var(--text);
  }
  .ttab.active {
    background: var(--accent-bg);
    color: var(--accent);
  }
  .ttab.dead .tname {
    text-decoration: line-through;
    opacity: 0.7;
  }
  .tname {
    padding: 5px 4px 5px 10px;
    font-size: 12.5px;
    font-weight: 500;
    color: inherit;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .ttab input {
    width: 150px;
    margin: 2px 0 2px 4px;
    padding: 2px 6px;
    font-size: 12.5px;
  }
  .tx {
    display: inline-flex;
    align-items: center;
    flex: none;
    margin-right: 4px;
    padding: 3px;
    border-radius: 4px;
    color: inherit;
    opacity: 0.6;
    font-size: 11.5px;
    white-space: nowrap;
  }
  .tx:hover {
    opacity: 1;
    background: var(--bg-3);
  }
  .tx.sure {
    opacity: 1;
    padding: 2px 6px;
    color: var(--rose);
    background: var(--rose-bg);
  }
  .tools {
    display: flex;
    align-items: center;
    gap: 2px;
    flex: none;
  }
  .tools .btn,
  .tabs > .btn {
    flex: none;
  }
  .btn.active {
    color: var(--accent);
    background: var(--accent-bg);
  }
  .cmds {
    position: relative;
  }
  .pop {
    position: absolute;
    top: calc(100% + 6px);
    right: 0;
    z-index: 30;
    width: 420px;
    max-height: min(70vh, 560px);
    overflow: auto;
    padding: 6px;
    border: 1px solid var(--border);
    border-radius: var(--radius);
    background: var(--bg-1);
    box-shadow: 0 12px 32px rgba(0, 0, 0, 0.35);
  }
  .ptitle {
    padding: 6px 8px 4px;
    font-size: 11px;
    font-weight: 600;
    color: var(--text-3);
    text-transform: uppercase;
    letter-spacing: 0.06em;
  }
  .snip {
    display: flex;
    align-items: center;
    gap: 2px;
    border-radius: var(--radius-s);
  }
  .snip:hover {
    background: var(--bg-hover);
  }
  .sname {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-width: 0;
    gap: 1px;
    padding: 6px 8px;
    text-align: left;
  }
  .sname b {
    font-size: 12.5px;
    font-weight: 500;
  }
  .sname span {
    font-size: 11.5px;
    color: var(--text-3);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .sbtn {
    display: inline-flex;
    flex: none;
    padding: 6px;
    border-radius: 4px;
    color: var(--text-3);
  }
  .sbtn:hover {
    color: var(--accent);
    background: var(--bg-3);
  }
  .padd {
    display: flex;
    flex-direction: column;
    gap: 6px;
    margin-top: 6px;
    padding: 8px 6px 4px;
    border-top: 1px solid var(--border);
  }
  .padd input {
    font-size: 12.5px;
  }
  .padd .btn {
    align-self: flex-start;
  }
  .hint {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    font-size: 11.5px;
  }
  .find {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 5px 12px;
    border-bottom: 1px solid var(--border);
    color: var(--text-3);
  }
  .find input {
    flex: 1;
    max-width: 360px;
    padding: 4px 8px;
    font-size: 12.5px;
  }
  .count {
    min-width: 76px;
    font-size: 12px;
  }
  .ended {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 6px 12px;
    border-bottom: 1px solid var(--border);
    background: var(--bg-2);
    font-size: 12.5px;
  }
  .none {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 10px;
    flex: 1;
  }
  .term {
    flex: 1;
    min-height: 0;
    padding: 8px 10px;
  }
  .term.hidden {
    display: none;
  }
  .term :global(.xterm) {
    height: 100%;
  }
  /* xterm paints the strip below the last full row black; let ours show. */
  .term :global(.xterm-viewport) {
    background-color: transparent !important;
  }
  .foot {
    display: flex;
    justify-content: space-between;
    gap: 16px;
    padding: 4px 12px;
    border-top: 1px solid var(--border);
    font-size: 11.5px;
    white-space: nowrap;
    overflow: hidden;
  }
</style>
