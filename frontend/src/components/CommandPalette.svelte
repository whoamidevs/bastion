<script lang="ts">
  import { tick } from 'svelte';
  import { app, toast, errText, openServer, openSecurity, openPlaybook, openFiles, openKeys, setTheme, selectedServer, type Tab, type SecTab } from '../lib/state.svelte';
  import { api } from '../lib/events';
  import { ghost } from '../lib/motion';
  import { Search } from 'lucide-svelte';

  type Cmd = { id: string; group: string; label: string; hint?: string; keys?: string; run: () => unknown };

  let q = $state('');
  let sel = $state(0);
  let input = $state<HTMLInputElement | null>(null);
  let playbooks = $state<{ id: string; title: string; category: string }[]>([]);
  const server = $derived(selectedServer());

  function onKey(e: KeyboardEvent) {
    if ((e.metaKey || e.ctrlKey) && !e.shiftKey && !e.altKey && e.key.toLowerCase() === 'k') {
      e.preventDefault();
      e.stopPropagation();
      app.palette ? close() : open();
    }
  }
  async function open() {
    app.palette = true;
    q = '';
    sel = 0;
    await tick();
    input?.focus();
    if (server) {
      api.Playbooks(server.ID).then((ps) => (playbooks = (ps ?? []).filter((p) => p.category !== 'plugin-remove'))).catch(() => {});
    }
  }
  function close() {
    app.palette = false;
  }

  const tabs: [Tab, string][] = [
    ['overview', 'Обзор'], ['stats', 'Статистика'], ['security', 'Безопасность'], ['services', 'Сервисы'], ['logs', 'Логи'],
    ['playbooks', 'Плейбуки'], ['plugins', 'Плагины'], ['files', 'Файлы'], ['terminal', 'Терминал'], ['journal', 'Журнал'],
  ];
  const secTabs: [SecTab, string, string][] = [
    ['compromise', 'Признаки взлома', 'вирус майнер руткит suid debsums взломан'],
    ['encrypt', 'Шифрование', 'luks хранилище пароль диск подкачка swap restic копии бэкап'],
    ['logins', 'Кто заходил', 'входы логины ssh'], ['bans', 'Блокировки fail2ban', 'бан разблокировать'], ['ports', 'Порты наружу', 'фаервол открытые'],
    ['users', 'Пользователи и ключи', 'authorized_keys sudo'], ['scheduled', 'Задачи по расписанию', 'cron таймеры'], ['drift', 'Изменения настроек', 'diff конфиги'],
  ];

  const commands = $derived.by(() => {
    const out: Cmd[] = [];
    const sv = server;
    const path = q.trim();
    if (sv && (path.startsWith('/') || path.startsWith('~'))) {
      out.push({ id: 'file', group: 'Файлы', label: `Открыть ${path}`, hint: sv.Name, run: () => openFiles(path) });
    }
    if (sv) {
      if (sv.state === 'online') out.push({ id: 'disc', group: sv.Name, label: 'Отключиться', run: () => api.Disconnect(sv.ID) });
      else out.push({ id: 'conn', group: sv.Name, label: 'Подключиться', run: () => api.Connect(sv.ID).catch((e) => toast('error', errText(e))) });
      for (const [t, label] of tabs) {
        if (t === 'security') out.push({ id: 'sec-checks', group: sv.Name, label: 'Проверка безопасности', hint: 'вкладка', run: () => openSecurity('checks') });
        else out.push({ id: 'tab-' + t, group: sv.Name, label, hint: 'вкладка', run: () => (app.tab = t) });
      }
      if (sv.Env?.Docker) out.push({ id: 'tab-docker', group: sv.Name, label: 'Docker', hint: 'вкладка', run: () => (app.tab = 'docker') });
      if (sv.Env?.Coolify) out.push({ id: 'tab-coolify', group: sv.Name, label: 'Coolify', hint: 'вкладка', run: () => (app.tab = 'coolify') });
      for (const [t, label, kw] of secTabs) out.push({ id: 'sec-' + t, group: sv.Name, label, hint: 'безопасность · ' + kw, run: () => openSecurity(t) });
      out.push({ id: 'reboot', group: sv.Name, label: 'Перезагрузить сервер', hint: 'с подтверждением', run: () => { app.tab = 'overview'; app.ask = 'reboot'; } });
      out.push({ id: 'updates', group: sv.Name, label: 'Обновить пакеты', run: () => openPlaybook('updates', { all: 'yes' }) });
      out.push({ id: 'baseline', group: sv.Name, label: 'Новый сервер за 5 минут', hint: 'ключ, фаервол, fail2ban, обновления', run: () => (app.baseline = sv.ID) });
      out.push({ id: 'rotate', group: sv.Name, label: 'Сменить ключ входа', hint: 'ротация ssh-ключа', run: () => openKeys(sv.ID) });
      out.push({
        id: 'pdf', group: sv.Name, label: 'PDF-отчёт о безопасности', run: async () => {
          try {
            toast('ok', `PDF-отчёт сохранён: ${await api.SavePDFReport(sv.ID)}`, 8000);
          } catch (e) {
            toast('error', errText(e));
          }
        },
      });
      out.push({ id: 'issue', group: sv.Name, label: 'Описание проблемы для вопроса', hint: 'логи', run: () => { app.tab = 'logs'; app.ask = 'issue'; } });
      for (const p of playbooks) out.push({ id: 'pb-' + p.id, group: 'Плейбуки', label: p.title, hint: p.category === 'plugin' ? 'плагин' : 'плейбук', run: () => openPlaybook(p.id) });
    }
    for (const s of app.servers) {
      if (s.ID === sv?.ID) continue;
      out.push({ id: 'srv-' + s.ID, group: 'Серверы', label: s.Name, hint: `${s.User}@${s.Host}${s.state === 'online' ? ' · онлайн' : ''}`, run: () => openServer(s.ID) });
    }
    out.push({ id: 'new', group: 'Bastion Terminal', label: 'Добавить сервер', run: () => (app.wizard = {}) });
    out.push({ id: 'keys', group: 'Bastion Terminal', label: 'SSH-ключи', hint: 'создать ключ, какие серверы его знают', run: () => openKeys() });
    out.push({ id: 'settings', group: 'Bastion Terminal', label: 'Настройки', run: () => (app.view = 'settings') });
    out.push({ id: 'theme', group: 'Bastion Terminal', label: app.theme === 'dark' ? 'Светлая тема' : 'Тёмная тема', run: () => setTheme(app.theme === 'dark' ? 'light' : 'dark') });
    return out;
  });

  // Subsequence match over label + hint; earlier and contiguous matches score higher.
  function score(c: Cmd, query: string): number {
    if (!query) return 1;
    const hay = (c.label + ' ' + (c.hint ?? '') + ' ' + c.group).toLowerCase();
    const words = query.toLowerCase().split(/\s+/).filter(Boolean);
    let total = 0;
    for (const w of words) {
      const i = hay.indexOf(w);
      if (i >= 0) {
        total += 100 - Math.min(i, 60) + (c.label.toLowerCase().startsWith(w) ? 50 : 0);
        continue;
      }
      let pos = 0;
      let gaps = 0;
      for (const ch of w) {
        const j = hay.indexOf(ch, pos);
        if (j < 0) return 0;
        gaps += j - pos;
        pos = j + 1;
      }
      total += Math.max(1, 40 - gaps);
    }
    return total;
  }
  const list = $derived(
    commands
      .map((c) => ({ c, s: c.id === 'file' ? 1000 : score(c, q.trim().startsWith('/') ? '' : q) }))
      .filter((x) => x.s > 0)
      .sort((a, b) => b.s - a.s)
      .slice(0, 40)
      .map((x) => x.c),
  );
  $effect(() => {
    void q;
    sel = 0;
  });

  async function exec(c: Cmd | undefined) {
    if (!c) return;
    close();
    if (app.view !== 'server' && server && c.group === server.Name) app.view = 'server';
    await c.run();
  }
  function nav(e: KeyboardEvent) {
    if (e.key === 'ArrowDown') {
      e.preventDefault();
      sel = Math.min(sel + 1, list.length - 1);
      document.getElementById('pal-' + sel)?.scrollIntoView({ block: 'nearest' });
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      sel = Math.max(sel - 1, 0);
      document.getElementById('pal-' + sel)?.scrollIntoView({ block: 'nearest' });
    } else if (e.key === 'Enter') {
      e.preventDefault();
      void exec(list[sel]);
    } else if (e.key === 'Escape') {
      e.preventDefault();
      close();
    }
  }
</script>

<svelte:window onkeydowncapture={onKey} />

{#if app.palette}
  <div class="backdrop" use:ghost={'.pal'} role="presentation" onmousedown={(e) => e.target === e.currentTarget && close()}>
    <div class="pal pop-in" role="dialog" aria-label="Команды">
      <div class="in">
        <Search size={16} />
        <input bind:this={input} bind:value={q} onkeydown={nav} placeholder={server ? `Команда, вкладка, плейбук или путь к файлу на ${server.Name}…` : 'Сервер или команда…'} spellcheck="false" autocomplete="off" />
        <kbd>esc</kbd>
      </div>
      <div class="list">
        {#each list as c, i (c.id)}
          {#if i === 0 || list[i - 1].group !== c.group}<div class="grp">{c.group}</div>{/if}
          <button id={'pal-' + i} class="item" class:sel={i === sel} onmousemove={() => (sel = i)} onclick={() => exec(c)}>
            <span class="lbl">{c.label}</span>
            {#if c.hint}<span class="hint">{c.hint}</span>{/if}
          </button>
        {:else}
          <div class="none muted">Ничего не нашлось. Путь к файлу начинайте с «/».</div>
        {/each}
      </div>
    </div>
  </div>
{/if}

<style>
  .backdrop {
    position: fixed;
    inset: 0;
    background: rgba(0, 0, 0, 0.35);
    animation: backdrop-in 0.14s ease-out;
    z-index: 200;
    display: flex;
    justify-content: center;
    align-items: flex-start;
    padding-top: 12vh;
  }
  .pal {
    width: min(620px, calc(100vw - 32px));
    background: var(--bg-1);
    border: 1px solid var(--border);
    border-radius: var(--radius);
    box-shadow: 0 20px 60px rgba(0, 0, 0, 0.35);
    overflow: hidden;
  }
  .in {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 10px 14px;
    border-bottom: 1px solid var(--border);
    color: var(--text-3);
  }
  .in input {
    flex: 1;
    border: 0;
    background: transparent;
    font-size: 15px;
    padding: 4px 0;
    color: var(--text);
    outline: none;
    box-shadow: none;
  }
  kbd {
    font-size: 10.5px;
    border: 1px solid var(--border);
    border-radius: 4px;
    padding: 1px 5px;
    color: var(--text-3);
  }
  .list {
    max-height: 56vh;
    overflow-y: auto;
    padding: 6px;
  }
  .grp {
    font-size: 11px;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--text-3);
    padding: 8px 10px 4px;
  }
  .item {
    display: flex;
    align-items: baseline;
    gap: 10px;
    width: 100%;
    text-align: left;
    padding: 7px 10px;
    border-radius: var(--radius-s);
  }
  .item.sel {
    background: var(--accent-bg);
  }
  .item.sel .lbl {
    color: var(--accent);
  }
  .lbl {
    font-weight: 500;
  }
  .hint {
    color: var(--text-3);
    font-size: 12px;
    margin-left: auto;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .none {
    padding: 14px;
  }
</style>
