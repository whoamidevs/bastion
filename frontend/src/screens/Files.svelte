<script lang="ts">
  import { fromFileManager, isMac, mod } from '../lib/platform';
  import type { desktop } from '../../wailsjs/go/models';
  import { EventsOn, OnFileDrop, OnFileDropOff } from '../../wailsjs/runtime/runtime';
  import { api } from '../lib/events';
  import { app, toast, errText } from '../lib/state.svelte';
  import { newTab, shq } from '../lib/terminals.svelte';
  import { bytes, time } from '../lib/format';
  import Waiting from '../components/Waiting.svelte';
  import { ghost } from '../lib/motion';
  import Modal from '../components/Modal.svelte';
  import { onDestroy, onMount, tick, untrack } from 'svelte';
  import {
    Folder, FolderOpen, File as FileIcon, FileArchive, Link2, ArrowUp, RefreshCw, FolderPlus, FilePlus, Upload, Download, Trash2, Pencil, Save,
    Eye, EyeOff, Home, X, Search, Copy, Scissors, ClipboardPaste, Lock, Package, PackageOpen, Star, MoreHorizontal, ArrowDownUp, CheckCircle2,
    AlertTriangle, RotateCcw, Sigma, ClipboardCopy, FolderUp, SquareTerminal,
  } from 'lucide-svelte';

  let { server }: { server: desktop.ServerView } = $props();

  type Entry = { name: string; path: string; size: number; is_dir: boolean; is_link: boolean; perms: string; owner?: string; group?: string; mod_time: string };
  type Listing = { path: string; parent: string; home: string; entries: Entry[] };
  type Content = { path: string; text: string; size: number; truncated: boolean; binary: boolean; perms: string };
  type SaveInfo = { backup?: string; check?: string; check_ok?: boolean | null; check_output?: string; restored?: boolean };

  // --- state -----------------------------------------------------------------
  // Raw: a folder may hold thousands of files, and it is always replaced whole.
  let listing = $state.raw<Listing | null>(null);
  let pathInput = $state('');
  let showHidden = $state(false);
  let busy = $state(false);
  let error = $state('');
  let picked = $state.raw<string[]>([]); // checked rows (paths)
  let anchor = $state<string | null>(null); // for shift-click ranges
  let opened = $state<Entry | null>(null); // file in the viewer
  let content = $state<Content | null>(null);
  let draft = $state('');
  let saveInfo = $state<SaveInfo | null>(null);
  const dirty = $derived(content != null && !content.binary && draft !== content.text);
  let renaming = $state<{ entry: Entry; name: string } | null>(null);
  let transfer = $state<{ kind: string; path: string; done: number; total: number; files: number; index: number } | null>(null);
  let filter = $state('');
  let sortKey = $state<'name' | 'size' | 'mtime'>('name');
  let sortDesc = $state(false);
  let sizes = $state<Record<string, { bytes: number; partial: boolean } | 'busy'>>({});
  let clip = $state<{ mode: 'copy' | 'cut'; paths: string[]; from: string } | null>(null);
  let search = $state.raw<{ query: string; dir: string; busy: boolean; entries: Entry[]; truncated: boolean; timed_out: boolean } | null>(null);
  let menu = $state<{ x: number; y: number; entry: Entry | null } | null>(null);
  let ask = $state<{ kind: 'folder' | 'file' | 'archive'; value: string } | null>(null);
  let confirmDel = $state<string[] | null>(null);
  let chmod = $state<{ paths: string[]; bits: boolean[]; recursive: boolean; fileBits: boolean[]; anyDir: boolean } | null>(null);
  let pins = $state<string[]>([]);
  let filterEl = $state<HTMLInputElement | null>(null);
  let archivePaths = $state<string[]>([]); // what the "Сжать в архив" dialog packs

  // --- derived ---------------------------------------------------------------
  const entries = $derived(listing?.entries ?? []);
  const byName = new Intl.Collator('ru', { numeric: true, sensitivity: 'base' });
  const visible = $derived.by(() => {
    const q = filter.trim().toLowerCase();
    const list = entries.filter((e) => (showHidden || !e.name.startsWith('.')) && (!q || e.name.toLowerCase().includes(q)));
    const dir = sortDesc ? -1 : 1;
    const when = sortKey === 'mtime' ? new Map(list.map((e) => [e.path, new Date(e.mod_time).getTime()])) : null;
    return list.sort((a, b) => {
      if (a.is_dir !== b.is_dir) return a.is_dir ? -1 : 1;
      let d = 0;
      if (sortKey === 'size') d = (a.is_dir ? sizeOf(a.path) : a.size) - (b.is_dir ? sizeOf(b.path) : b.size);
      else if (when) d = when.get(a.path)! - when.get(b.path)!;
      if (d === 0) d = byName.compare(a.name, b.name);
      return d * dir;
    });
  });
  const isPicked = $derived(new Set(picked));
  const isCut = $derived(new Set(clip?.mode === 'cut' ? clip.paths : []));
  const pickedEntries = $derived(entries.filter((e) => isPicked.has(e.path)));
  const pickedBytes = $derived(pickedEntries.reduce((n, e) => n + (e.is_dir ? 0 : e.size), 0));
  const allPicked = $derived(visible.length > 0 && visible.every((e) => isPicked.has(e.path)));

  // Only the rows near the visible part of a long list are in the page: one
  // with thousands of files would otherwise freeze the window for seconds.
  const LONG = 80;
  const AROUND = 15; // spare rows above and below, for quick scrolling
  let tbody = $state<HTMLElement | null>(null);
  let rowH = $state(31);
  let span = $state.raw({ from: 0, to: LONG });
  const rows = $derived.by(() => {
    if (visible.length <= LONG) return { list: visible, above: 0, below: 0 };
    const to = Math.min(visible.length, span.to);
    const from = Math.max(0, Math.min(span.from, to - 1));
    return { list: visible.slice(from, to), above: from * rowH, below: (visible.length - to) * rowH };
  });
  function look() {
    const box = tbody?.closest('.content');
    if (!tbody || !box) return;
    const row = tbody.querySelector('tr[data-row]:not(:has(form))');
    const h = row?.getBoundingClientRect().height;
    if (h && Math.abs(h - rowH) > 0.01) rowH = h;
    const top = box.getBoundingClientRect().top - tbody.getBoundingClientRect().top;
    // In steps, so that most scroll events change nothing.
    const first = Math.floor(top / rowH / 10) * 10;
    const from = Math.max(0, first - AROUND);
    const to = Math.max(from + 1, first + 10 + Math.ceil(box.clientHeight / rowH) + AROUND);
    if (from !== span.from || to !== span.to) span = { from, to };
  }
  $effect(() => {
    const box = tbody?.closest('.content');
    if (!box || visible.length <= LONG) return;
    look();
    const ro = new ResizeObserver(look);
    ro.observe(box);
    box.addEventListener('scroll', look, { passive: true });
    return () => {
      ro.disconnect();
      box.removeEventListener('scroll', look);
    };
  });
  // Renaming by key starts in the row, which may be scrolled away.
  $effect(() => {
    const path = renaming?.entry.path;
    const box = tbody?.closest('.content');
    if (!path || !tbody || !box) return;
    untrack(() => {
      if (rows.list.some((e) => e.path === path)) return;
      const i = visible.findIndex((e) => e.path === path);
      if (i < 0) return;
      box.scrollTop += tbody!.getBoundingClientRect().top - box.getBoundingClientRect().top + i * rowH - box.clientHeight / 2;
      look();
    });
  });
  const crumbs = $derived.by(() => {
    const parts = (listing?.path ?? '').split('/').filter(Boolean);
    const out = [{ name: '/', path: '/' }];
    let acc = '';
    for (const part of parts) out.push({ name: part, path: (acc += '/' + part) });
    return out;
  });
  const places = $derived.by(() => {
    const home = listing?.home ?? '';
    const base = [
      { label: 'Домой', path: home },
      { label: '/', path: '/' },
      { label: 'Настройки /etc', path: '/etc' },
      { label: 'Журналы /var/log', path: '/var/log' },
      { label: 'Сайты /var/www', path: '/var/www' },
      { label: 'Временные /tmp', path: '/tmp' },
    ].filter((p) => p.path);
    return { base, pins: pins.filter((p) => !base.some((b) => b.path === p)) };
  });
  const pinned = $derived(listing ? pins.includes(listing.path) : false);

  function sizeOf(p: string): number {
    const s = sizes[p];
    return s && s !== 'busy' ? s.bytes : -1;
  }
  const isArchive = (name: string) => /\.(tar\.gz|tgz|tar\.bz2|tbz2|tar\.xz|txz|tar\.zst|tar|zip)$/i.test(name);
  const join = (dir: string, name: string) => dir.replace(/\/$/, '') + '/' + name;
  const dirOf = (p: string) => p.replace(/\/[^/]*$/, '') || '/';

  // --- pins (per server, per viewer) -----------------------------------------
  const pinKey = () => `bastion.files.pins.${server.ID}`;
  function loadPins() {
    try {
      pins = JSON.parse(localStorage.getItem(pinKey()) ?? '[]');
    } catch {
      pins = [];
    }
  }
  function togglePin() {
    if (!listing) return;
    pins = pinned ? pins.filter((p) => p !== listing!.path) : [...pins, listing.path];
    try {
      localStorage.setItem(pinKey(), JSON.stringify(pins));
    } catch {
      /* storage unavailable: pins live for this session only */
    }
  }

  // --- navigation ------------------------------------------------------------
  let loadSeq = 0;
  async function load(dir: string, keepViewer = false) {
    const seq = ++loadSeq;
    busy = true;
    error = '';
    try {
      const l = (await api.ListDir(server.ID, dir)) as any;
      if (seq !== loadSeq) return; // a newer navigation won
      if (l && !l.entries) l.entries = [];
      const moved = l.path !== listing?.path;
      listing = l;
      pathInput = l.path;
      if (moved) {
        picked = [];
        anchor = null;
        filter = '';
        search = null;
      } else {
        const there = new Set(l.entries.map((e: Entry) => e.path));
        picked = picked.filter((p) => there.has(p));
      }
      if (!keepViewer && moved) closeViewer();
    } catch (e) {
      if (seq === loadSeq) error = errText(e);
    } finally {
      if (seq === loadSeq) busy = false;
    }
  }
  const reload = () => load(listing?.path ?? '', true);

  function go(ev: Event) {
    ev.preventDefault();
    void load(pathInput);
  }

  // --- selection -------------------------------------------------------------
  function togglePick(e: Entry, ev?: MouseEvent) {
    if (ev?.shiftKey && anchor) {
      const names = visible.map((x) => x.path);
      const [a, b] = [names.indexOf(anchor), names.indexOf(e.path)].sort((x, y) => x - y);
      if (a >= 0 && b >= 0) {
        picked = Array.from(new Set([...picked, ...names.slice(a, b + 1)]));
        return;
      }
    }
    picked = picked.includes(e.path) ? picked.filter((p) => p !== e.path) : [...picked, e.path];
    anchor = e.path;
  }
  function pickAll() {
    picked = allPicked ? [] : visible.map((e) => e.path);
  }

  function rowClick(e: Entry, ev: MouseEvent) {
    if (ev.metaKey || ev.ctrlKey || ev.shiftKey) {
      togglePick(e, ev);
      return;
    }
    void open(e);
  }

  // Targets of an action: the right-clicked row, or the checked rows.
  function targets(entry: Entry | null): string[] {
    if (entry && !picked.includes(entry.path)) return [entry.path];
    return picked.length ? picked : entry ? [entry.path] : [];
  }

  // --- viewer / editor -------------------------------------------------------
  async function open(e: Entry) {
    if (e.is_dir) {
      if (!busy) await load(e.path);
      return;
    }
    if (dirty && !confirm('В открытом файле есть несохранённые изменения. Закрыть без сохранения?')) return;
    opened = e;
    content = null;
    saveInfo = null;
    try {
      content = (await api.ReadFile(server.ID, e.path)) as any;
      draft = content?.text ?? '';
    } catch (err) {
      toast('error', errText(err));
      opened = null;
    }
  }
  function closeViewer() {
    opened = null;
    content = null;
    saveInfo = null;
  }

  async function save() {
    if (!content || !dirty) return;
    busy = true;
    try {
      const r = (await api.SaveFile(server.ID, content.path, draft)) as SaveInfo;
      saveInfo = r;
      if (r.restored) {
        toast('error', 'Проверка не прошла — прежняя версия возвращена автоматически');
        const fresh = (await api.ReadFile(server.ID, content.path)) as any;
        content = fresh;
        draft = fresh.text;
      } else {
        content = { ...content, text: draft };
        if (r.check_ok === false) toast('warn', 'Файл сохранён, но проверка нашла ошибку');
        else toast('ok', `Сохранено: ${content.path}`);
      }
      await reload();
    } catch (e) {
      toast('error', errText(e));
    } finally {
      busy = false;
    }
  }

  async function restore() {
    if (!content || !saveInfo?.backup) return;
    try {
      await api.RestoreBackup(server.ID, saveInfo.backup, content.path);
      const fresh = (await api.ReadFile(server.ID, content.path)) as any;
      content = fresh;
      draft = fresh.text;
      saveInfo = null;
      toast('ok', 'Прежняя версия возвращена');
      await reload();
    } catch (e) {
      toast('error', errText(e));
    }
  }

  function editorKey(ev: KeyboardEvent) {
    if ((ev.metaKey || ev.ctrlKey) && ev.key.toLowerCase() === 's') {
      ev.preventDefault();
      void save();
    }
    if (ev.key === 'Tab' && !ev.shiftKey) {
      ev.preventDefault();
      const t = ev.target as HTMLTextAreaElement;
      const [s, e] = [t.selectionStart, t.selectionEnd];
      draft = draft.slice(0, s) + '\t' + draft.slice(e);
      void tick().then(() => t.setSelectionRange(s + 1, s + 1));
    }
  }

  // --- operations ------------------------------------------------------------
  async function run(what: string, fn: () => Promise<unknown>, ok?: string) {
    busy = true;
    try {
      await fn();
      if (ok) toast('ok', ok);
      return true;
    } catch (e) {
      toast('error', `${what}: ${errText(e)}`);
      return false;
    } finally {
      busy = false;
      await reload();
    }
  }

  async function submitAsk() {
    if (!ask || !listing) return;
    const v = ask.value.trim();
    if (!v) return;
    if (v.includes('/')) {
      toast('error', 'Имя не должно содержать «/»');
      return;
    }
    const a = ask;
    ask = null;
    if (a.kind === 'folder') await run('Папка', () => api.MakeDir(server.ID, join(listing!.path, v)));
    else if (a.kind === 'file') {
      if (await run('Файл', () => api.CreateFile(server.ID, join(listing!.path, v)))) {
        await open({ name: v, path: join(listing!.path, v), size: 0, is_dir: false, is_link: false, perms: '', mod_time: '' });
      }
    } else {
      await run('Архив', () => api.Compress(server.ID, archivePaths, v), 'Архив создан');
    }
  }
  function askArchive(paths: string[]) {
    archivePaths = paths;
    const first = paths[0].split('/').pop() ?? 'архив';
    ask = { kind: 'archive', value: paths.length === 1 ? first : 'архив' };
  }

  async function rename() {
    if (!renaming || !listing) return;
    const name = renaming.name.trim();
    if (!name || name === renaming.entry.name) {
      renaming = null;
      return;
    }
    const from = renaming.entry.path;
    renaming = null;
    await run('Переименование', () => api.RenamePath(server.ID, from, join(listing!.path, name)));
  }

  async function del(paths: string[]) {
    confirmDel = null;
    if (opened && paths.some((p) => opened!.path === p || opened!.path.startsWith(p + '/'))) closeViewer();
    await run('Удаление', () => api.DeletePaths(server.ID, paths), paths.length === 1 ? 'Удалено' : `Удалено: ${paths.length}`);
    picked = [];
  }

  function toClip(mode: 'copy' | 'cut', paths: string[]) {
    if (!paths.length || !listing) return;
    clip = { mode, paths, from: listing.path };
    toast('ok', `${mode === 'copy' ? 'Скопировано' : 'Вырезано'}: ${paths.length}. Откройте нужную папку и нажмите «Вставить сюда».`);
  }
  async function paste() {
    if (!clip || !listing) return;
    const c = clip;
    const dest = listing.path;
    if (c.mode === 'copy') await run('Копирование', () => api.CopyPaths(server.ID, c.paths, dest), 'Скопировано');
    else if (await run('Перемещение', () => api.MovePaths(server.ID, c.paths, dest), 'Перемещено')) clip = null;
  }

  async function dirSize(e: Entry) {
    sizes[e.path] = 'busy';
    try {
      const r = (await api.DirSize(server.ID, e.path)) as any;
      sizes[e.path] = { bytes: r.bytes, partial: r.partial };
    } catch (err) {
      delete sizes[e.path];
      toast('error', errText(err));
    }
  }

  async function extract(e: Entry) {
    busy = true;
    try {
      const to = await api.Extract(server.ID, e.path);
      toast('ok', `Распаковано в ${to}`);
    } catch (err) {
      toast('error', errText(err));
    } finally {
      busy = false;
      await reload();
    }
  }

  async function download(paths: string[]) {
    if (!paths.length) return;
    try {
      const single = paths.length === 1 ? entries.find((e) => e.path === paths[0]) : null;
      const local = single && !single.is_dir ? await api.DownloadFile(server.ID, single.path, '') : await api.DownloadPaths(server.ID, paths, '');
      if (local) toast('ok', `Скачано в ${local}`, 8000);
    } catch (err) {
      toast('error', errText(err));
    }
  }

  async function upload(locals: string[], pickDir = false) {
    if (!listing) return;
    try {
      const n = await api.UploadPaths(server.ID, listing.path, locals, pickDir);
      if (n) toast('ok', `Загружено файлов: ${n}`);
    } catch (err) {
      toast('error', errText(err));
    } finally {
      await reload();
    }
  }

  async function copyPath(p: string) {
    try {
      await navigator.clipboard.writeText(p);
      toast('ok', 'Путь скопирован');
    } catch {
      toast('error', 'Не получилось скопировать путь');
    }
  }

  // --- search ----------------------------------------------------------------
  async function deepSearch() {
    if (!listing || !filter.trim()) return;
    const q = filter.trim();
    search = { query: q, dir: listing.path, busy: true, entries: [], truncated: false, timed_out: false };
    try {
      const r = (await api.SearchFiles(server.ID, listing.path, q)) as any;
      if (search?.query === q) search = { ...search, busy: false, entries: r.entries ?? [], truncated: r.truncated, timed_out: r.timed_out };
    } catch (e) {
      search = null;
      toast('error', errText(e));
    }
  }
  async function openFound(e: Entry) {
    if (e.is_dir) return load(e.path);
    await load(dirOf(e.path));
    await open(e);
  }

  // --- permissions -----------------------------------------------------------
  const who = ['Владелец', 'Группа', 'Остальные'];
  const what = ['чтение', 'запись', 'запуск / вход'];
  function bitsOf(perms: string): boolean[] {
    return perms.slice(1, 10).split('').map((c) => c !== '-' && c !== 'S' && c !== 'T');
  }
  function octal(bits: boolean[]): string {
    let s = '';
    for (let i = 0; i < 3; i++) s += String((bits[i * 3] ? 4 : 0) + (bits[i * 3 + 1] ? 2 : 0) + (bits[i * 3 + 2] ? 1 : 0));
    return s;
  }
  function fromOctal(v: string): boolean[] | null {
    if (!/^[0-7]{3}$/.test(v)) return null;
    return v.split('').flatMap((d) => [4, 2, 1].map((m) => (Number(d) & m) !== 0));
  }
  function openChmod(paths: string[]) {
    const first = entries.find((e) => e.path === paths[0]);
    const bits = bitsOf(first?.perms ?? '-rw-r--r--');
    const chosen = new Set(paths);
    const anyDir = entries.some((e) => e.is_dir && chosen.has(e.path));
    const fileBits = bits.map((b, i) => (i % 3 === 2 ? false : b));
    chmod = { paths, bits, recursive: false, fileBits, anyDir };
  }
  function permWords(bits: boolean[]): string {
    const part = (i: number) => {
      const r = [bits[i * 3] && 'читать', bits[i * 3 + 1] && 'менять', bits[i * 3 + 2] && 'запускать'].filter(Boolean);
      return r.length ? r.join(', ') : 'ничего';
    };
    return `Владелец может ${part(0)}; группа — ${part(1)}; остальные — ${part(2)}.`;
  }
  async function applyChmod() {
    if (!chmod) return;
    const c = chmod;
    chmod = null;
    await run('Права', () => api.ChmodPaths(server.ID, c.paths, octal(c.bits), c.recursive ? octal(c.fileBits) : '', c.recursive), 'Права изменены');
  }

  // --- context menu & keyboard -----------------------------------------------
  function openMenu(ev: MouseEvent, entry: Entry | null) {
    ev.preventDefault();
    ev.stopPropagation();
    const w = 240,
      h = 380;
    menu = { x: Math.min(ev.clientX, window.innerWidth - w - 8), y: Math.min(ev.clientY, window.innerHeight - h - 8), entry };
  }
  function act(fn: () => unknown) {
    // Run first: the menu items read the clicked entry from `menu`, which is
    // gone once the menu closes.
    void fn();
    menu = null;
  }

  function onKey(ev: KeyboardEvent) {
    const t = ev.target as HTMLElement;
    if (t.closest('input, textarea, [contenteditable]') || ask || confirmDel || chmod) return;
    const mod = ev.metaKey || ev.ctrlKey;
    const k = ev.key.toLowerCase();
    if (ev.key === 'Escape') {
      if (menu) menu = null;
      else if (picked.length) picked = [];
      else if (search) search = null;
      return;
    }
    if (mod && k === 'a') {
      ev.preventDefault();
      picked = visible.map((e) => e.path);
    } else if (mod && k === 'c' && picked.length) {
      ev.preventDefault();
      toClip('copy', picked);
    } else if (mod && k === 'x' && picked.length) {
      ev.preventDefault();
      toClip('cut', picked);
    } else if (mod && k === 'v' && clip) {
      ev.preventDefault();
      void paste();
    } else if ((ev.key === 'Delete' || (mod && ev.key === 'Backspace')) && picked.length) {
      ev.preventDefault();
      confirmDel = [...picked];
    } else if (ev.key === 'Backspace' && listing && listing.path !== '/') {
      ev.preventDefault();
      void load(listing.parent);
    } else if (ev.key === 'F2' && picked.length === 1) {
      const e = entries.find((x) => x.path === picked[0]);
      if (e) renaming = { entry: e, name: e.name };
    } else if (ev.key === 'Enter' && picked.length === 1) {
      const e = entries.find((x) => x.path === picked[0]);
      if (e) void open(e);
    } else if (ev.key === '/') {
      ev.preventDefault();
      filterEl?.focus();
    }
  }

  // --- events ----------------------------------------------------------------
  const offProgress = EventsOn('sftp:progress', (ev: any) => {
    if (ev.server_id !== server.ID) return;
    if (ev.finished) {
      transfer = null;
      if (ev.error && ev.error !== 'передача отменена') toast('error', `Передача ${ev.path} не удалась: ${ev.error}`);
      else if (ev.error) toast('warn', 'Передача отменена');
      return;
    }
    transfer = { kind: ev.kind, path: ev.path, done: ev.done, total: ev.total, files: ev.files ?? 0, index: ev.index ?? 0 };
  });

  onMount(() => {
    loadPins();
    try {
      // Native window only: files dropped from Finder/Explorer onto the list are uploaded.
      OnFileDrop((_x, _y, paths) => {
        if (paths?.length && listing) void upload(paths);
      }, true);
    } catch {
      /* browser preview: no native drop */
    }
  });
  onDestroy(() => {
    offProgress();
    try {
      OnFileDropOff();
    } catch {
      /* not in the native window */
    }
  });

  $effect(() => {
    if (server.state === 'online' && !listing && !busy && !error) {
      // Another tab (Stats → "В файлах") may ask to open a specific folder.
      let want = '';
      try {
        want = sessionStorage.getItem('bastion.files.open') ?? '';
        sessionStorage.removeItem('bastion.files.open');
      } catch {
        /* no storage */
      }
      void (async () => {
        await load(want);
        // A file path (from the command palette): open its folder and the file.
        if (want && error) {
          error = '';
          await load(dirOf(want));
          const e = (listing as any)?.entries?.find((x: Entry) => x.path === want);
          if (e) await open(e);
        }
      })();
    }
    if (server.state !== 'online') {
      listing = null;
      closeViewer();
    }
  });

  // A new terminal tab that starts in the given folder.
  function termIn(dir: string) {
    newTab(server.ID, { command: `cd -- ${shq(dir)}` });
    app.tab = 'terminal';
  }
</script>

<svelte:window onkeydown={onKey} onmousedown={(e) => { if (menu && !(e.target as HTMLElement).closest('.menu')) menu = null; }} />

{#if server.state !== 'online'}
  <Waiting {server} text="Файлы откроются, когда сервер будет подключён." />
{:else}
  <div class="files fade-in" class:split={opened}>
    <div class="browser card" style="--wails-drop-target: drop" oncontextmenu={(e) => openMenu(e, null)} role="region" aria-label="Файлы на сервере">
      <div class="drop-hint"><Upload size={22} /> Отпустите, чтобы загрузить в <span class="mono">{listing?.path}</span></div>

      <!-- address bar -->
      <div class="toolbar">
        <button class="btn sm ghost" title="В домашнюю папку" onclick={() => load(listing?.home ?? '')}><Home size={14} /></button>
        <button class="btn sm ghost" title="На уровень выше (Backspace)" onclick={() => load(listing?.parent ?? '/')} disabled={!listing || listing.path === '/'}><ArrowUp size={14} /></button>
        <form class="pathform" onsubmit={go}>
          <input class="mono" bind:value={pathInput} placeholder="/путь/к/папке" spellcheck="false" aria-label="Путь" />
        </form>
        <button class="btn sm ghost" title={pinned ? 'Убрать из избранного' : 'Добавить папку в избранное'} onclick={togglePin} disabled={!listing}><Star size={14} class={pinned ? 'starred' : ''} /></button>
        <button class="btn sm ghost" title="Обновить" onclick={reload}><RefreshCw size={14} class={busy ? 'spin' : ''} /></button>
        <button class="btn sm ghost" title={showHidden ? 'Не показывать скрытые файлы' : 'Показать скрытые файлы (с точкой в начале)'} onclick={() => (showHidden = !showHidden)}>{#if showHidden}<EyeOff size={14} />{:else}<Eye size={14} />{/if}</button>
      </div>

      <!-- quick places -->
      <div class="places">
        {#each places.base as p}
          <button class="chip" class:active={listing?.path === p.path} onclick={() => load(p.path)}>{p.label}</button>
        {/each}
        {#each places.pins as p}
          <button class="chip pin" class:active={listing?.path === p} onclick={() => load(p)} title={p}><Star size={11} /> {p.split('/').pop() || '/'}</button>
        {/each}
      </div>

      <!-- actions -->
      <div class="toolbar actions">
        <button class="btn sm" onclick={() => (ask = { kind: 'folder', value: '' })}><FolderPlus size={14} /> Папка</button>
        <button class="btn sm" onclick={() => (ask = { kind: 'file', value: '' })}><FilePlus size={14} /> Файл</button>
        <button class="btn sm primary" onclick={() => upload([])} title="Можно выбрать несколько файлов. Ещё можно перетащить файлы {fromFileManager} прямо в список."><Upload size={14} /> Загрузить файлы</button>
        <button class="btn sm" onclick={() => upload([], true)}><FolderUp size={14} /> Папку</button>
        <form class="filter" onsubmit={(e) => { e.preventDefault(); void deepSearch(); }}>
          <Search size={13} class="fico" />
          <input bind:this={filterEl} bind:value={filter} placeholder="Фильтр по имени ( / )" spellcheck="false" aria-label="Фильтр по имени" />
          {#if filter}<button type="button" class="btn sm ghost icon" title="Очистить" onclick={() => { filter = ''; search = null; }}><X size={12} /></button>{/if}
        </form>
        <button class="btn sm" onclick={deepSearch} disabled={!filter.trim()} title="Искать это имя во всех вложенных папках"><Search size={14} /> Искать глубже</button>
      </div>

      <div class="crumbs">
        {#each crumbs as c, i}
          {#if i > 0}<span class="dim">/</span>{/if}
          <button class="crumb" class:current={c.path === listing?.path} onclick={() => load(c.path)}>{c.name}</button>
        {/each}
        {#if busy}<span class="muted small count">работаю…</span>{:else if listing}<span class="muted small count">{visible.length} из {entries.length}</span>{/if}
      </div>

      <!-- clipboard & selection bars -->
      {#if clip}
        <div class="bar clipbar">
          <ClipboardPaste size={14} />
          <span class="grow">{clip.mode === 'copy' ? 'Скопировано' : 'Вырезано'}: {clip.paths.length} из <span class="mono">{clip.from}</span></span>
          <button class="btn sm primary" onclick={paste} disabled={busy || (clip.mode === 'cut' && clip.from === listing?.path)}>Вставить сюда</button>
          <button class="btn sm ghost" onclick={() => (clip = null)}>Отмена</button>
        </div>
      {/if}
      {#if picked.length}
        <div class="bar selbar">
          <span class="grow">Выбрано: <b>{picked.length}</b>{#if pickedBytes} · {bytes(pickedBytes)}{/if}</span>
          <button class="btn sm" onclick={() => download(picked)}><Download size={13} /> Скачать</button>
          <button class="btn sm" onclick={() => toClip('copy', picked)} title="{mod}C"><Copy size={13} /> Копировать</button>
          <button class="btn sm" onclick={() => toClip('cut', picked)} title="{mod}X"><Scissors size={13} /> Вырезать</button>
          <button class="btn sm" onclick={() => askArchive(picked)}><Package size={13} /> В архив</button>
          <button class="btn sm" onclick={() => openChmod(picked)}><Lock size={13} /> Права</button>
          <button class="btn sm danger" onclick={() => (confirmDel = [...picked])}><Trash2 size={13} /> Удалить</button>
          <button class="btn sm ghost icon" title="Снять выделение (Esc)" onclick={() => (picked = [])}><X size={13} /></button>
        </div>
      {/if}

      {#if transfer}
        <div class="transfer">
          <div class="row">
            <span class="grow">
              {transfer.kind === 'upload' ? 'Загружаю' : 'Скачиваю'}
              {#if transfer.files > 1}файл {transfer.index} из {transfer.files}:{/if}
              <span class="mono">{transfer.path.split('/').pop()}</span> · {bytes(transfer.done)} / {bytes(transfer.total)}
            </span>
            <button class="btn sm ghost" onclick={() => api.CancelTransfer(server.ID)}>Отменить</button>
          </div>
          <div class="track"><div class="fill" style="transform:translateX({(transfer.total ? (transfer.done / transfer.total) * 100 : 0) - 100}%)"></div></div>
        </div>
      {/if}

      {#if error}
        <div class="empty"><p class="bad">{error}</p><button class="btn" onclick={() => load(listing?.home ?? '/')}>В домашнюю папку</button></div>
      {:else if !listing}
        <div class="empty"><p class="muted">Открываю папку…</p></div>
      {:else if search}
        <div class="results">
          <div class="row">
            <b class="grow">Поиск «{search.query}» в <span class="mono">{search.dir}</span> и вложенных папках</b>
            <button class="btn sm ghost" onclick={() => (search = null)}><X size={13} /> Закрыть</button>
          </div>
          {#if search.busy}
            <p class="muted pulse">Ищу… Через Tor это может занять до минуты.</p>
          {:else}
            <p class="muted small">
              Найдено: {search.entries.length}{#if search.truncated} (показаны первые {search.entries.length}, уточните запрос){/if}{#if search.timed_out} · поиск остановлен через 45 секунд, результаты неполные{/if}
            </p>
            <ul class="found">
              {#each search.entries as e (e.path)}
                <li><button class="foundrow" onclick={() => openFound(e)}>
                  {#if e.is_dir}<FolderOpen size={14} class="ico accent" />{:else}<FileIcon size={14} class="ico" />{/if}
                  <span class="mono">{e.path}</span>
                </button></li>
              {:else}
                <li class="muted">Ничего не нашлось. Поиск не заходит на другие диски и в системные папки вроде /proc.</li>
              {/each}
            </ul>
          {/if}
        </div>
      {:else}
        <div class="table-wrap" class:dimmed={busy}>
          <table class="table compact ftable">
            <colgroup><col style="width:30px" /><col /><col style="width:96px" /><col style="width:128px" /><col style="width:104px" /><col style="width:96px" /><col style="width:96px" /></colgroup>
            <thead>
              <tr>
                <th><input type="checkbox" checked={allPicked} onchange={pickAll} aria-label="Выбрать всё" /></th>
                {#each [['name', 'Имя'], ['size', 'Размер'], ['mtime', 'Изменён']] as [k, label]}
                  <th class:num={k === 'size'}>
                    <button class="sort" class:on={sortKey === k} onclick={() => { if (sortKey === k) sortDesc = !sortDesc; else { sortKey = k as typeof sortKey; sortDesc = k !== 'name'; } }}>
                      {label}{#if sortKey === k}<span class="arrow">{sortDesc ? '↓' : '↑'}</span>{:else}<ArrowDownUp size={11} class="dim" />{/if}
                    </button>
                  </th>
                {/each}
                <th>Права</th><th>Владелец</th><th></th>
              </tr>
            </thead>
            <tbody bind:this={tbody}>
              {#if listing.path !== '/'}
                <tr class="frow" onclick={() => load(listing!.parent)}><td></td><td class="namecell"><div class="name"><Folder size={14} class="ico dim" /> <span class="muted">..</span></div></td><td></td><td></td><td></td><td></td><td></td></tr>
              {/if}
              {#if rows.above}<tr aria-hidden="true"><td class="gap" colspan="7" style="height:{rows.above}px"></td></tr>{/if}
              {#each rows.list as e (e.path)}
                {@const sz = sizes[e.path]}
                <tr class="frow" data-row class:active={opened?.path === e.path} class:picked={isPicked.has(e.path)} class:cut={isCut.has(e.path)} onclick={(ev) => rowClick(e, ev)} oncontextmenu={(ev) => openMenu(ev, e)}>
                  <td onclick={(ev) => { ev.stopPropagation(); togglePick(e, ev); }}><input type="checkbox" checked={isPicked.has(e.path)} aria-label="Выбрать {e.name}" tabindex="-1" /></td>
                  <td class="namecell"><div class="name">
                    {#if e.is_dir}<FolderOpen size={14} class="ico accent" />{:else if e.is_link}<Link2 size={14} class="ico violet" />{:else if isArchive(e.name)}<FileArchive size={14} class="ico amber" />{:else}<FileIcon size={14} class="ico" />{/if}
                    {#if renaming?.entry.path === e.path}
                      <!-- svelte-ignore a11y_click_events_have_key_events a11y_no_noninteractive_element_interactions -->
                      <form class="inline" onsubmit={(ev) => { ev.preventDefault(); void rename(); }} onclick={(ev) => ev.stopPropagation()}>
                        <!-- svelte-ignore a11y_autofocus -->
                        <input class="mono" bind:value={renaming.name} autofocus onkeydown={(ev) => ev.key === 'Escape' && (renaming = null)} />
                        <button class="btn sm primary" type="submit">Ок</button>
                        <button class="btn sm" type="button" onclick={() => (renaming = null)}>Отмена</button>
                      </form>
                    {:else}
                      <span class:bold={e.is_dir} title={e.name}>{e.name}</span>
                    {/if}
                  </div></td>
                  <td class="num mono muted">
                    {#if !e.is_dir}<span title="{e.size} байт">{bytes(e.size)}</span>
                    {:else if sz === 'busy'}<span class="pulse">считаю…</span>
                    {:else if sz}<span title={sz.partial ? 'Часть вложенных папок недоступна — размер может быть больше' : ''}>{sz.partial ? '≈ ' : ''}{bytes(sz.bytes)}</span>
                    {:else}<button class="linkish" title="Посчитать размер папки" onclick={(ev) => { ev.stopPropagation(); void dirSize(e); }}><Sigma size={12} /></button>{/if}
                  </td>
                  <td class="muted nowrap">{time(e.mod_time, true)}</td>
                  <td class="mono dim"><button class="linkish mono" title="Изменить права" onclick={(ev) => { ev.stopPropagation(); openChmod(targets(e)); }}>{e.perms}</button></td>
                  <td class="muted nowrap owner" title="{e.owner ?? ''}{e.group && e.group !== e.owner ? ' : ' + e.group : ''}">{e.owner ?? ''}{#if e.group && e.group !== e.owner}<span class="dim">:{e.group}</span>{/if}</td>
                  <td class="acts" onclick={(ev) => ev.stopPropagation()}>
                    <button class="btn sm ghost" title="Скачать" onclick={() => download([e.path])}><Download size={13} /></button>
                    <button class="btn sm ghost" title="Переименовать (F2)" onclick={() => (renaming = { entry: e, name: e.name })}><Pencil size={13} /></button>
                    <button class="btn sm ghost" title="Ещё действия" onclick={(ev) => openMenu(ev, e)}><MoreHorizontal size={13} /></button>
                  </td>
                </tr>
              {:else}
                <tr><td colspan="7" class="muted">
                  {#if filter}Нет имён, где есть «{filter}». Нажмите «Искать глубже», чтобы поискать во вложенных папках.
                  {:else}Папка пуста{#if !showHidden && entries.length} (скрытые файлы спрятаны){/if}. Перетащите сюда файлы {fromFileManager}, чтобы загрузить их.{/if}
                </td></tr>
              {/each}
              {#if rows.below}<tr aria-hidden="true"><td class="gap" colspan="7" style="height:{rows.below}px"></td></tr>{/if}
            </tbody>
          </table>
        </div>
        <p class="hint muted">Щелчок открывает, {isMac ? '⌘' : 'Ctrl'} или Shift + щелчок — выделяет. Правая кнопка — все действия. {mod}C / {mod}X / {mod}V — копировать, вырезать, вставить; Delete — удалить; F2 — переименовать.</p>
      {/if}
    </div>

    {#if opened}
      <div class="viewer card">
        <div class="vhead">
          <div class="grow">
            <b class="mono">{opened.name}</b>
            <span class="muted small">{bytes(content?.size ?? opened.size)} · {content?.perms ?? opened.perms}{#if content && !content.binary} · строк: {draft.split('\n').length}{/if}{#if content?.truncated} · показаны первые 512 КБ{/if}</span>
          </div>
          {#if content && !content.binary && !content.truncated}
            <button class="btn sm primary" onclick={save} disabled={!dirty || busy} title="{mod}S"><Save size={14} /> Сохранить</button>
          {/if}
          <button class="btn sm ghost" title="Скачать" onclick={() => download([opened!.path])}><Download size={14} /></button>
          <button class="btn sm ghost" title="Закрыть" onclick={() => { if (!dirty || confirm('Закрыть без сохранения?')) closeViewer(); }}><X size={14} /></button>
        </div>
        {#if saveInfo && (saveInfo.check || saveInfo.backup)}
          <div class="saveinfo" class:ok={saveInfo.check_ok === true} class:fail={saveInfo.check_ok === false}>
            {#if saveInfo.check_ok === true}
              <p><CheckCircle2 size={14} /> {saveInfo.check}: ошибок нет.</p>
            {:else if saveInfo.check_ok === false}
              <p><AlertTriangle size={14} /> <b>{saveInfo.check}: найдена ошибка.</b> {#if saveInfo.restored}Прежняя версия возвращена автоматически — с ошибкой в этом файле перестанет работать sudo.{:else}Изменения сохранены, но программа с такими настройками может не запуститься после перезапуска.{/if}</p>
              {#if saveInfo.check_output}<pre class="mono checkout selectable">{saveInfo.check_output}</pre>{/if}
              {#if !saveInfo.restored && saveInfo.backup}<button class="btn sm" onclick={restore}><RotateCcw size={13} /> Вернуть прежнюю версию</button>{/if}
            {:else if saveInfo.check}
              <p class="muted">{saveInfo.check}.</p>
            {/if}
            {#if saveInfo.backup}<p class="muted small">Прежняя версия сохранена: <span class="mono selectable">{saveInfo.backup}</span></p>{/if}
          </div>
        {/if}
        {#if !content}
          <p class="muted">Читаю файл…</p>
        {:else if content.binary}
          <div class="empty"><p class="muted">Это не текстовый файл. Его можно скачать, но не посмотреть здесь.</p>
            {#if isArchive(opened.name)}<button class="btn" onclick={() => extract(opened!)}><PackageOpen size={14} /> Распаковать рядом</button>{/if}
          </div>
        {:else}
          <textarea class="mono editor" bind:value={draft} spellcheck="false" readonly={content.truncated} onkeydown={editorKey} aria-label="Содержимое файла"></textarea>
          {#if content.truncated}<p class="warn small">Файл большой, редактирование отключено, чтобы не обрезать его. Скачайте и правьте локально.</p>{/if}
          {#if dirty}<p class="warn small">Есть несохранённые изменения ({mod}S — сохранить). Прежняя версия будет сохранена в ~/.bastion-backups на сервере; настройки nginx, SSH, sudo, JSON и YAML проверяются после сохранения.</p>{/if}
        {/if}
      </div>
    {/if}
  </div>

  {#if menu}
    {@const e = menu.entry}
    {@const t = targets(e)}
    <!-- svelte-ignore a11y_click_events_have_key_events a11y_no_noninteractive_element_interactions -->
    <div class="menu menu-in" use:ghost style="transform-origin:0 0;left:{menu.x}px;top:{menu.y}px" role="menu" tabindex="-1" onclick={(ev) => ev.stopPropagation()}>
      {#if e}
        <div class="mtitle mono">{t.length > 1 ? `Выбрано: ${t.length}` : e.name}</div>
        {#if t.length === 1}<button onclick={() => act(() => open(e))}>{#if e.is_dir}<FolderOpen size={13} /> Открыть папку{:else}<Eye size={13} /> Открыть{/if}</button>{/if}
        <button onclick={() => act(() => download(t))}><Download size={13} /> Скачать</button>
        {#if t.length === 1}<button onclick={() => act(() => (renaming = { entry: e, name: e.name }))}><Pencil size={13} /> Переименовать <kbd>F2</kbd></button>{/if}
        <hr />
        <button onclick={() => act(() => toClip('copy', t))}><Copy size={13} /> Копировать <kbd>{mod}C</kbd></button>
        <button onclick={() => act(() => toClip('cut', t))}><Scissors size={13} /> Вырезать <kbd>{mod}X</kbd></button>
        {#if clip}<button onclick={() => act(paste)}><ClipboardPaste size={13} /> Вставить сюда <kbd>{mod}V</kbd></button>{/if}
        <hr />
        <button onclick={() => act(() => openChmod(t))}><Lock size={13} /> Права доступа…</button>
        {#if e.is_dir && t.length === 1}<button onclick={() => act(() => dirSize(e))}><Sigma size={13} /> Посчитать размер</button>{/if}
        <button onclick={() => act(() => askArchive(t))}><Package size={13} /> Сжать в архив .tar.gz</button>
        {#if !e.is_dir && t.length === 1 && isArchive(e.name)}<button onclick={() => act(() => extract(e))}><PackageOpen size={13} /> Распаковать рядом</button>{/if}
        <button onclick={() => act(() => copyPath(e.path))}><ClipboardCopy size={13} /> Скопировать путь</button>
        {#if e.is_dir && t.length === 1}<button onclick={() => act(() => termIn(e.path))}><SquareTerminal size={13} /> Открыть терминал в этой папке</button>{/if}
        <hr />
        <button class="danger" onclick={() => act(() => (confirmDel = t))}><Trash2 size={13} /> Удалить… <kbd>Del</kbd></button>
      {:else}
        <div class="mtitle mono">{listing?.path}</div>
        <button onclick={() => act(() => (ask = { kind: 'folder', value: '' }))}><FolderPlus size={13} /> Новая папка</button>
        <button onclick={() => act(() => (ask = { kind: 'file', value: '' }))}><FilePlus size={13} /> Новый файл</button>
        <button onclick={() => act(() => upload([]))}><Upload size={13} /> Загрузить файлы</button>
        {#if clip}<button onclick={() => act(paste)}><ClipboardPaste size={13} /> Вставить сюда <kbd>{mod}V</kbd></button>{/if}
        <button onclick={() => act(() => listing && copyPath(listing.path))}><ClipboardCopy size={13} /> Скопировать путь</button>
        <button onclick={() => act(() => listing && termIn(listing.path))}><SquareTerminal size={13} /> Открыть терминал здесь</button>
        <button onclick={() => act(reload)}><RefreshCw size={13} /> Обновить</button>
      {/if}
    </div>
  {/if}

  {#if ask}
    <Modal title={ask.kind === 'folder' ? 'Новая папка' : ask.kind === 'file' ? 'Новый файл' : 'Сжать в архив'} onclose={() => (ask = null)} width={460}>
      <form onsubmit={(e) => { e.preventDefault(); void submitAsk(); }}>
        <p class="muted small" style="margin:0 0 8px">
          {#if ask.kind === 'archive'}Архив .tar.gz появится рядом, в <span class="mono">{listing?.path}</span>. Внутрь попадёт выбранное: {archivePaths.length} шт.
          {:else}Будет создан{ask.kind === 'folder' ? 'а' : ''} в <span class="mono">{listing?.path}</span>{/if}
        </p>
        <!-- svelte-ignore a11y_autofocus -->
        <input class="mono wide" bind:value={ask.value} placeholder={ask.kind === 'folder' ? 'имя папки' : ask.kind === 'file' ? 'имя файла, например notes.txt' : 'имя архива'} autofocus />
      </form>
      {#snippet footer()}
        <button class="btn" onclick={() => (ask = null)}>Отмена</button>
        <button class="btn primary" onclick={submitAsk} disabled={!ask?.value.trim()}>Создать</button>
      {/snippet}
    </Modal>
  {/if}

  {#if confirmDel}
    {@const list = confirmDel}
    <Modal title="Удалить без возможности вернуть?" danger onclose={() => (confirmDel = null)} width={480}>
      <p style="margin:0 0 8px">Будет удалено с сервера: <b>{list.length}</b>. Папки — вместе со всем содержимым. Корзины на сервере нет.</p>
      <ul class="dellist mono">
        {#each list.slice(0, 8) as p}<li>{p}</li>{/each}
        {#if list.length > 8}<li class="muted">…и ещё {list.length - 8}</li>{/if}
      </ul>
      {#snippet footer()}
        <button class="btn" onclick={() => (confirmDel = null)}>Отмена</button>
        <button class="btn danger" onclick={() => del(list)}><Trash2 size={14} /> Удалить</button>
      {/snippet}
    </Modal>
  {/if}

  {#if chmod}
    <Modal title="Права доступа" onclose={() => (chmod = null)} width={560}>
      <p class="muted small" style="margin:0 0 10px">{chmod.paths.length === 1 ? chmod.paths[0] : `Выбрано: ${chmod.paths.length}`}</p>
      <table class="perm">
        <thead><tr><th></th>{#each what as w}<th>{w}</th>{/each}</tr></thead>
        <tbody>
          {#each who as w, i}
            <tr><td>{w}</td>{#each [0, 1, 2] as j}<td><input type="checkbox" bind:checked={chmod.bits[i * 3 + j]} aria-label="{w}: {what[j]}" /></td>{/each}</tr>
          {/each}
        </tbody>
      </table>
      <div class="row" style="margin-top:10px;gap:8px">
        <span class="muted small">Цифрами:</span>
        <input class="mono octal" value={octal(chmod.bits)} maxlength="3" aria-label="Права цифрами"
          oninput={(e) => { const b = fromOctal((e.target as HTMLInputElement).value); if (b && chmod) chmod.bits = b; }} />
        <span class="small">{permWords(chmod.bits)}</span>
      </div>
      <p class="muted small" style="margin:8px 0 0">«Запуск» для папки означает право заходить в неё. Владелец — пользователь, которому принадлежит файл; группа — пользователи из его группы; остальные — все прочие учётные записи на сервере.</p>
      {#if chmod.anyDir}
        <label class="row" style="margin-top:12px;gap:8px"><input type="checkbox" bind:checked={chmod.recursive} /> Применить ко всему, что внутри папок</label>
        {#if chmod.recursive}
          <div class="row" style="margin-top:8px;gap:8px">
            <span class="small">Файлам внутри:</span>
            <input class="mono octal" value={octal(chmod.fileBits)} maxlength="3" aria-label="Права файлов цифрами"
              oninput={(e) => { const b = fromOctal((e.target as HTMLInputElement).value); if (b && chmod) chmod.fileBits = b; }} />
            <span class="muted small">Папкам — права выше. Файлам обычно не нужен «запуск», поэтому он по умолчанию снят.</span>
          </div>
        {/if}
      {/if}
      {#snippet footer()}
        <button class="btn" onclick={() => (chmod = null)}>Отмена</button>
        <button class="btn primary" onclick={applyChmod}><Lock size={14} /> Применить {octal(chmod!.bits)}</button>
      {/snippet}
    </Modal>
  {/if}
{/if}

<style>
  .dimmed {
    opacity: 0.5;
    pointer-events: none;
    transition: opacity 0.2s;
  }
  .files {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 14px;
    align-items: start;
  }
  .files.split {
    grid-template-columns: minmax(0, 3fr) minmax(0, 2fr);
  }
  @media (max-width: 1180px) {
    .files.split {
      grid-template-columns: 1fr;
    }
  }
  .browser {
    position: relative;
  }
  .drop-hint {
    display: none;
  }
  :global(.browser.wails-drop-target-active) {
    outline: 2px dashed var(--accent);
    outline-offset: -6px;
  }
  :global(.browser.wails-drop-target-active) .drop-hint {
    display: flex;
    position: absolute;
    inset: 0;
    z-index: 5;
    align-items: center;
    justify-content: center;
    gap: 10px;
    background: color-mix(in srgb, var(--bg-1) 85%, transparent);
    color: var(--accent);
    font-weight: 600;
    border-radius: var(--radius);
  }
  .toolbar {
    display: flex;
    align-items: center;
    gap: 6px;
    flex-wrap: wrap;
  }
  .toolbar.actions {
    margin-top: 8px;
  }
  .pathform {
    flex: 1 1 240px;
    min-width: 0;
  }
  .pathform input {
    width: 100%;
    font-size: 12.5px;
    padding: 5px 9px;
  }
  :global(.starred) {
    color: var(--amber);
    fill: var(--amber);
  }
  .places {
    display: flex;
    gap: 6px;
    flex-wrap: wrap;
    margin-top: 8px;
  }
  .places .chip {
    font-size: 12px;
  }
  .chip.pin {
    display: inline-flex;
    align-items: center;
    gap: 4px;
  }
  .filter {
    position: relative;
    flex: 1 1 200px;
    min-width: 160px;
    display: flex;
    align-items: center;
  }
  .filter input {
    width: 100%;
    padding: 5px 28px 5px 28px;
    font-size: 12.5px;
  }
  .filter :global(.fico) {
    position: absolute;
    left: 9px;
    color: var(--text-3);
    pointer-events: none;
  }
  .filter .btn {
    position: absolute;
    right: 3px;
  }
  .crumbs {
    display: flex;
    align-items: center;
    gap: 4px;
    flex-wrap: wrap;
    margin: 10px 0 8px;
    font-size: 12.5px;
  }
  .crumb {
    padding: 1px 4px;
    border-radius: 4px;
    color: var(--text-2);
  }
  .crumb:hover {
    background: var(--bg-hover);
  }
  .crumb.current {
    color: var(--accent);
    font-weight: 600;
  }
  .count {
    margin-left: auto;
  }
  .bar {
    display: flex;
    align-items: center;
    gap: 6px;
    flex-wrap: wrap;
    padding: 6px 8px;
    margin-bottom: 8px;
    border-radius: var(--radius-s);
    font-size: 12.5px;
  }
  .selbar {
    background: var(--accent-bg);
  }
  .clipbar {
    background: var(--violet-bg);
  }
  .grow {
    flex: 1;
    min-width: 0;
  }
  .row {
    display: flex;
    align-items: center;
  }
  .inline {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
  }
  .inline input {
    padding: 4px 8px;
    font-size: 12.5px;
  }
  .transfer {
    margin: 0 0 10px;
    font-size: 12.5px;
  }
  .track {
    height: 6px;
    border-radius: 999px;
    background: var(--bg-3);
    overflow: hidden;
    margin-top: 6px;
  }
  .fill {
    height: 100%;
    background: var(--accent);
    transition: transform 0.2s linear;
  }
  .gap {
    padding: 0;
    border: 0;
  }
  .frow {
    cursor: pointer;
    height: 31px; /* the same for folders and files: a long list is placed by it */
  }
  .frow:hover td {
    background: var(--bg-hover);
  }
  .frow.picked td {
    background: var(--accent-bg);
  }
  .frow.active td {
    background: var(--bg-3);
  }
  .frow.cut {
    opacity: 0.5;
  }
  .ftable {
    table-layout: fixed;
    min-width: 760px;
  }
  .ftable th {
    white-space: nowrap;
  }
  .sort {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    color: inherit;
    font: inherit;
  }
  .sort.on {
    color: var(--text);
  }
  .arrow {
    color: var(--accent);
  }
  .namecell {
    overflow: hidden;
  }
  .name {
    display: flex;
    align-items: center;
    gap: 7px;
    min-width: 0;
  }
  .name > span {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .name > .inline {
    flex: 1;
  }
  .name :global(.ico) {
    flex: none;
    color: var(--text-3);
  }
  .name :global(.ico.accent),
  .found :global(.ico.accent) {
    color: var(--accent);
  }
  .name :global(.ico.violet) {
    color: var(--violet);
  }
  .name :global(.ico.amber) {
    color: var(--amber);
  }
  .bold {
    font-weight: 600;
  }
  .num {
    text-align: right;
    white-space: nowrap;
  }
  .nowrap,
  td.dim,
  td.acts {
    white-space: nowrap;
  }
  .owner {
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .linkish {
    color: inherit;
    font: inherit;
    padding: 0 2px;
    border-radius: 4px;
  }
  .linkish:hover {
    color: var(--accent);
    background: var(--bg-hover);
  }
  .acts {
    text-align: right;
  }
  .acts .btn {
    padding: 2px 5px;
    opacity: 0;
  }
  .frow:hover .acts .btn,
  .frow.picked .acts .btn {
    opacity: 1;
  }
  .hint {
    font-size: 11.5px;
    margin: 10px 2px 0;
  }
  .results .row {
    gap: 8px;
    margin-bottom: 6px;
  }
  .found {
    list-style: none;
    margin: 6px 0 0;
    padding: 0;
    max-height: 60vh;
    overflow: auto;
  }
  .found li {
    content-visibility: auto;
    contain-intrinsic-size: auto 29px;
  }
  .foundrow {
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
    text-align: left;
    padding: 5px 6px;
    border-radius: 6px;
    font-size: 12.5px;
    color: var(--text);
  }
  .foundrow:hover {
    background: var(--bg-hover);
  }
  .viewer {
    position: sticky;
    top: 0;
    display: flex;
    flex-direction: column;
    max-height: calc(100vh - var(--topbar-h) - 100px);
  }
  .vhead {
    display: flex;
    align-items: center;
    gap: 6px;
    margin-bottom: 10px;
  }
  .vhead .small {
    display: block;
    font-size: 11.5px;
  }
  .saveinfo {
    padding: 8px 10px;
    border-radius: var(--radius-s);
    background: var(--bg-2);
    margin-bottom: 10px;
    font-size: 12.5px;
    display: grid;
    gap: 6px;
  }
  .saveinfo p {
    margin: 0;
    display: flex;
    gap: 6px;
    align-items: baseline;
    flex-wrap: wrap;
  }
  .saveinfo.ok {
    background: var(--mint-bg);
  }
  .saveinfo.ok p:first-child {
    color: var(--mint);
  }
  .saveinfo.fail {
    background: var(--rose-bg);
  }
  .checkout {
    margin: 0;
    max-height: 140px;
    overflow: auto;
    font-size: 11.5px;
    white-space: pre-wrap;
    background: var(--bg-1);
    padding: 6px 8px;
    border-radius: 6px;
  }
  .editor {
    flex: 1;
    min-height: 320px;
    width: 100%;
    resize: vertical;
    font-size: 12px;
    line-height: 1.45;
    white-space: pre;
    overflow: auto;
    tab-size: 4;
  }
  .small {
    font-size: 12px;
  }
  .viewer .small {
    margin-top: 8px;
  }
  .menu {
    position: fixed;
    z-index: 50;
    min-width: 230px;
    max-width: 300px;
    background: var(--bg-1);
    border: 1px solid var(--border-strong);
    border-radius: var(--radius);
    box-shadow: var(--shadow);
    padding: 5px;
    font-size: 12.5px;
  }
  .menu .mtitle {
    padding: 4px 8px 6px;
    color: var(--text-3);
    font-size: 11.5px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .menu button {
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
    padding: 6px 8px;
    border-radius: 6px;
    text-align: left;
    color: var(--text);
  }
  .menu button:hover {
    background: var(--bg-hover);
  }
  .menu button.danger {
    color: var(--rose);
  }
  .menu kbd {
    margin-left: auto;
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--text-3);
  }
  .menu hr {
    border: 0;
    border-top: 1px solid var(--border);
    margin: 4px 2px;
  }
  .wide {
    width: 100%;
  }
  .dellist {
    margin: 0;
    padding-left: 18px;
    font-size: 12px;
    max-height: 180px;
    overflow: auto;
  }
  .perm {
    border-collapse: collapse;
    width: 100%;
    font-size: 13px;
  }
  .perm th {
    font-weight: 500;
    color: var(--text-3);
    font-size: 12px;
    text-align: center;
    padding: 4px;
  }
  .perm td {
    padding: 5px 4px;
    border-top: 1px solid var(--border);
  }
  .perm td:not(:first-child) {
    text-align: center;
  }
  .octal {
    width: 64px;
    padding: 4px 8px;
    text-align: center;
  }
</style>
