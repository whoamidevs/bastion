<script lang="ts">
  // "Место на дисках": used / free / total per filesystem, with a drill-down
  // into the largest folders (one `du` level per click).
  import { api } from '../lib/events';
  import { app, errText, toast } from '../lib/state.svelte';
  import { bytes } from '../lib/format';
  import { HardDrive, Search, ChevronRight, ArrowLeft, FolderOpen, AlertTriangle, X } from 'lucide-svelte';

  type Disk = { Mount: string; FS: string; Size: number; Used: number; Avail: number; UsePct: number; InodePct: number };
  type Usage = { path: string; total: number; entries: { path: string; bytes: number }[]; partial: boolean };

  let { serverID, disks }: { serverID: string; disks: Disk[] } = $props();

  const names: Record<string, string> = {
    '/': 'Основной диск',
    '/boot': 'Загрузочный раздел',
    '/boot/efi': 'Раздел загрузки EFI',
    '/home': 'Домашние папки',
    '/var': 'Данные программ (/var)',
    '/srv': 'Данные сервисов (/srv)',
    '/tmp': 'Временные файлы',
  };
  const title = (m: string) => names[m] ?? m;

  const total = $derived(disks.reduce((a, d) => ({ size: a.size + d.Size, used: a.used + d.Used, avail: a.avail + d.Avail }), { size: 0, used: 0, avail: 0 }));
  // df's "Use%" is used / (used + available): space reserved for root counts as neither.
  const reserved = (d: Disk) => Math.max(0, d.Size - d.Used - d.Avail);
  const part = (n: number, d: Disk) => (d.Size ? (n / d.Size) * 100 : 0);
  const level = (d: Disk): 'bad' | 'warn' | 'ok' => (d.UsePct >= 90 ? 'bad' : d.UsePct >= 75 ? 'warn' : 'ok');
  const color = { bad: 'var(--rose)', warn: 'var(--amber)', ok: 'var(--sky)' };

  // Drill-down state: a stack of folders, one per disk at a time.
  let open = $state<string | null>(null); // mount being explored
  let stack = $state<Usage[]>([]);
  let busy = $state(false);

  async function explore(dir: string, mount: string, push = true) {
    if (open !== mount) stack = [];
    open = mount;
    busy = true;
    try {
      const u = (await api.DiskUsage(serverID, dir)) as Usage;
      stack = push ? [...stack, u] : [u];
    } catch (e) {
      toast('error', errText(e));
      if (!stack.length) open = null;
    } finally {
      busy = false;
    }
  }
  function back() {
    stack = stack.slice(0, -1);
    if (!stack.length) open = null;
  }
  function close() {
    open = null;
    stack = [];
  }
  function openInFiles(p: string) {
    try {
      sessionStorage.setItem('bastion.files.open', p);
    } catch {
      /* no storage: Files opens the home folder */
    }
    app.tab = 'files';
  }
  const cur = $derived(stack.at(-1));
  const maxBytes = $derived(Math.max(1, ...(cur?.entries ?? []).map((e) => e.bytes)));
</script>

<div class="card">
  <div class="head">
    <h3><HardDrive size={15} /> Место на дисках</h3>
    {#if disks.length > 1}<span class="muted small">всего свободно {bytes(total.avail)} из {bytes(total.size)}</span>{/if}
  </div>

  {#if !disks.length}
    <p class="muted">Сервер не сообщил о дисках.</p>
  {/if}

  {#each disks as d (d.Mount)}
    {@const lv = level(d)}
    <div class="disk">
      <div class="row1">
        <b>{title(d.Mount)}</b>
        {#if title(d.Mount) !== d.Mount}<span class="mono muted small">{d.Mount}</span>{/if}
        <span class="mono dim small" title="Устройство">{d.FS}</span>
        <span class="pctv mono" style="color:{color[lv]}">{d.UsePct.toFixed(0)}% занято</span>
      </div>
      <div class="bar" role="img" aria-label="Занято {bytes(d.Used)}, свободно {bytes(d.Avail)} из {bytes(d.Size)}">
        <span class="used" style="width:{part(d.Used, d)}%;background:{color[lv]}"></span>
        <span class="res" style="width:{part(reserved(d), d)}%" title="Зарезервировано системой"></span>
      </div>
      <div class="nums">
        <span><i style="background:{color[lv]}"></i>Занято <b class="mono">{bytes(d.Used)}</b></span>
        <span><i class="free"></i>Свободно <b class="mono">{bytes(d.Avail)}</b></span>
        <span class="muted">Всего <span class="mono">{bytes(d.Size)}</span></span>
        {#if reserved(d) > 0}<span class="muted" title="Часть диска, которую система держит для администратора, чтобы сервер не встал, когда место кончится у программ">резерв системы <span class="mono">{bytes(reserved(d))}</span></span>{/if}
        {#if d.InodePct}<span class="muted" class:warn={d.InodePct >= 80} title="Сколько из возможного числа файлов уже создано. Если дойдёт до 100%, новые файлы создать нельзя даже при свободном месте">файлы: {d.InodePct.toFixed(0)}% от предела</span>{/if}
        <button class="btn sm ghost explore" onclick={() => explore(d.Mount, d.Mount, false)} disabled={busy}><Search size={13} /> Что занимает место?</button>
      </div>
      {#if lv === 'bad'}
        <p class="alert"><AlertTriangle size={13} /> Место почти закончилось. Когда диск заполнится, перестанут писаться логи и базы данных, а сайты и сервисы могут упасть. Посмотрите, что занимает место, — чаще всего это журналы в /var/log, старые бэкапы или образы Docker.</p>
      {:else if d.InodePct >= 90}
        <p class="alert"><AlertTriangle size={13} /> Почти исчерпан предел числа файлов. Обычно это миллионы мелких файлов: кэш, сессии, очередь почты.</p>
      {/if}

      {#if open === d.Mount}
        <div class="drill">
          <div class="drillhead">
            {#if stack.length > 1}<button class="btn sm ghost" onclick={back}><ArrowLeft size={13} /> Назад</button>{/if}
            <span class="mono grow">{cur?.path ?? d.Mount}</span>
            {#if cur}<span class="muted small">{bytes(cur.total)}</span>{/if}
            {#if cur}<button class="btn sm ghost" onclick={() => openInFiles(cur!.path)} title="Открыть эту папку во вкладке «Файлы»"><FolderOpen size={13} /> В файлах</button>{/if}
            <button class="btn sm ghost icon" onclick={close} title="Закрыть"><X size={13} /></button>
          </div>
          {#if busy}
            <p class="muted pulse small">Считаю размеры папок… На большом диске или через Tor это может занять пару минут.</p>
          {:else if cur}
            {#if cur.partial}<p class="muted small">В некоторые папки нет доступа у пользователя сессии — их размер не учтён.</p>{/if}
            <ul>
              {#each cur.entries as e (e.path)}
                <li>
                  <button class="entry" onclick={() => explore(e.path, d.Mount)} title="Посмотреть, что внутри">
                    <span class="mono name">{e.path.split('/').pop() || e.path}</span>
                    <span class="track"><span style="width:{(e.bytes / maxBytes) * 100}%"></span></span>
                    <span class="mono size">{bytes(e.bytes)}</span>
                    <ChevronRight size={13} class="dim" />
                  </button>
                </li>
              {:else}
                <li class="muted small">Внутри нет папок — только файлы. Откройте папку во вкладке «Файлы», чтобы увидеть их.</li>
              {/each}
            </ul>
          {/if}
        </div>
      {/if}
    </div>
  {/each}
</div>

<style>
  .head {
    display: flex;
    align-items: baseline;
    gap: 12px;
    margin-bottom: 4px;
  }
  .head h3 {
    display: flex;
    align-items: center;
    gap: 7px;
    margin: 0;
    flex: 1;
  }
  .small {
    font-size: 12px;
  }
  .disk {
    padding: 12px 0;
    border-top: 1px solid var(--border);
  }
  .disk:first-of-type {
    border-top: 0;
  }
  .row1 {
    display: flex;
    align-items: baseline;
    gap: 8px;
    flex-wrap: wrap;
  }
  .pctv {
    margin-left: auto;
    font-weight: 600;
    font-size: 13px;
  }
  .bar {
    display: flex;
    height: 12px;
    border-radius: 999px;
    overflow: hidden;
    background: var(--mint-bg);
    margin: 8px 0;
    contain: strict; /* its parts change width: keep that layout inside */
  }
  .bar span {
    display: block;
    height: 100%;
    transition: width 0.6s var(--ease);
  }
  .bar .res {
    background: repeating-linear-gradient(45deg, var(--bg-3), var(--bg-3) 3px, var(--border-strong) 3px, var(--border-strong) 6px);
  }
  .nums {
    display: flex;
    align-items: center;
    gap: 6px 16px;
    flex-wrap: wrap;
    font-size: 12.5px;
  }
  .nums i {
    display: inline-block;
    width: 8px;
    height: 8px;
    border-radius: 2px;
    margin-right: 6px;
  }
  .nums i.free {
    background: var(--mint);
  }
  .explore {
    margin-left: auto;
  }
  .alert {
    display: flex;
    gap: 6px;
    align-items: baseline;
    margin: 8px 0 0;
    padding: 7px 10px;
    border-radius: var(--radius-s);
    background: var(--rose-bg);
    font-size: 12.5px;
  }
  .drill {
    margin-top: 10px;
    padding: 8px 10px;
    border-radius: var(--radius-s);
    background: var(--bg-2);
  }
  .drillhead {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 12.5px;
    margin-bottom: 6px;
  }
  .grow {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  ul {
    list-style: none;
    margin: 0;
    padding: 0;
  }
  .entry {
    display: grid;
    grid-template-columns: minmax(0, 1.2fr) minmax(0, 1fr) 80px 14px;
    align-items: center;
    gap: 10px;
    width: 100%;
    padding: 4px 6px;
    border-radius: 6px;
    text-align: left;
    color: var(--text);
    font-size: 12.5px;
  }
  .entry:hover {
    background: var(--bg-hover);
  }
  .name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .track {
    height: 6px;
    border-radius: 999px;
    background: var(--bg-3);
    overflow: hidden;
  }
  .track span {
    display: block;
    height: 100%;
    background: var(--sky);
    border-radius: 999px;
  }
  .size {
    text-align: right;
  }
</style>
