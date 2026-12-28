<script lang="ts">
  // "Очистка сервера" on the Stats tab: finds junk on the whole server, deletes
  // what is ticked, and says what the rest of the disk is taken by.
  import { onDestroy } from 'svelte';
  import type { desktop } from '../../wailsjs/go/models';
  import { api } from '../lib/events';
  import { app, errText, toast } from '../lib/state.svelte';
  import { bytes } from '../lib/format';
  import { cleanups, startCleanup } from '../lib/cleanup.svelte';
  import { Eraser, Search, X, AlertTriangle } from 'lucide-svelte';

  let { serverID, online, docker }: { serverID: string; online: boolean; docker: boolean } = $props();

  // careful: not ticked until the user decides.
  const kinds: Record<string, { title: string; about: string; careful?: boolean }> = {
    containers: { title: 'Логи контейнеров', about: 'Старые записи сайтов и баз, последние 2 МБ каждого лога останутся. Команда docker logs потом покажет их только с --tail' },
    journal: { title: 'Системный журнал', about: 'Старые записи. Последние 200 МБ останутся' },
    oldlogs: { title: 'Старые логи', about: 'Архивы логов из /var/log. Записи о входах на сервер останутся' },
    biglogs: { title: 'Разросшиеся логи', about: 'Файлы больше 100 МБ, в которые программы пишут сейчас. Станут пустыми, прежние записи пропадут', careful: true },
    packages: { title: 'Скачанные установщики пакетов', about: 'Пакеты уже установлены, эти файлы больше не нужны' },
    caches: { title: 'Кеши npm, pip и других программ', about: 'Скачаются снова, когда понадобятся' },
    crash: { title: 'Отчёты о сбоях программ', about: 'Нужны только разработчикам для разбора ошибок' },
    snaps: { title: 'Прежние версии программ snap', about: 'Вернуться на них после удаления нельзя' },
    unneeded: { title: 'Пакеты, которые система считает ненужными', about: 'Старые ядра и то, что ставилось вместе с удалёнными программами. Проверьте список перед удалением', careful: true },
    tmp: { title: 'Старые временные файлы', about: 'Из /tmp и /var/tmp, к которым не обращались больше 10 дней', careful: true },
  };
  const useNames: Record<string, string> = {
    images: 'Образы Docker, которые работают',
    volumes: 'Данные сайтов и баз (тома Docker)',
    layers: 'Файлы внутри контейнеров',
    docker: 'Остальное в папках Docker',
    swap: 'Файл подкачки',
  };
  const dirNames: Record<string, string> = {
    '/usr': 'Установленные программы',
    '/home': 'Домашние папки',
    '/root': 'Домашняя папка администратора',
    '/data': 'Данные Coolify и приложений',
    '/opt': 'Дополнительные программы',
    '/srv': 'Данные сервисов',
    '/boot': 'Загрузка системы и ядра',
    '/var/log': 'Все логи, вместе с теми, что выше',
    '/var/lib': 'Данные служб без Docker',
    '/var/www': 'Файлы сайтов',
    '/var/cache': 'Кеши системы',
    '/var/backups': 'Резервные копии',
  };

  const key = $derived(`${serverID}/all`);
  let view = $state<desktop.ServerJunk | null>(null);
  let scanning = $state(false);
  let asking = $state(false);
  let on = $state<Record<string, boolean>>({});
  const cleaning = $derived(!!cleanups[key]?.busy);
  const result = $derived(cleanups[key]?.result);
  const picked = $derived((view?.items ?? []).filter((i) => on[i.key]));
  const total = $derived(picked.reduce((n, i) => n + i.bytes, 0));
  const found = $derived((view?.items ?? []).reduce((n, i) => n + i.bytes, 0));

  async function scan() {
    scanning = true;
    asking = false;
    delete cleanups[key];
    try {
      const v = await api.ServerCleanupScan(serverID);
      on = Object.fromEntries(v.items.map((i) => [i.key, !kinds[i.key]?.careful]));
      view = v;
    } catch (e) {
      toast('error', errText(e), 9000);
    } finally {
      scanning = false;
    }
  }

  function clean() {
    asking = false;
    const req = { keys: picked.map((i) => i.key), packages: picked.find((i) => i.key === 'unneeded')?.details.map((d) => d.name) ?? [] };
    view = null;
    void startCleanup(serverID, key, 'Статистика', () => api.ServerCleanup(serverID, req), () => alive);
  }
  // The cleanup goes on when the user leaves the tab; its end is a toast then.
  let alive = true;
  onDestroy(() => (alive = false));

  // The Docker tab sends here with the search already asked for.
  $effect(() => {
    if (app.ask === 'junk' && online) {
      app.ask = '';
      if (!cleaning && !scanning) void scan();
    }
  });
</script>

<div class="card">
  <div class="head">
    <h3><Eraser size={15} /> Очистка сервера</h3>
    {#if view && !cleaning}
      <button class="btn sm ghost" onclick={scan} disabled={scanning || !online}>{scanning ? 'Ищу…' : 'посчитать заново'}</button>
      <button class="btn sm ghost icon" title="Закрыть" onclick={() => ((view = null), (asking = false))}><X size={13} /></button>
    {:else if !cleaning}
      <button class="btn sm" onclick={scan} disabled={scanning || !online}><Search size={13} /> {scanning ? 'Ищу…' : 'Найти лишнее'}</button>
    {/if}
  </div>

  {#if cleaning}
    <p class="muted pulse">Удаляю… Это может занять несколько минут. Сайты продолжают работать.</p>
  {:else if scanning && !view}
    <p class="muted pulse">Просматриваю весь диск. На большом диске это несколько минут, ничего не удаляется.</p>
  {:else if result}
    <p>{result.freed > 0 ? `Готово, освободилось ${bytes(result.freed)}.` : result.errors.length ? 'Место не освободилось.' : 'Готово. Свободного места заметно не прибавилось.'}</p>
    {#each result.errors as e}<p class="bad small selectable">{e}</p>{/each}
  {:else if !view}
    <p class="muted small">Логи, кеши, остатки обновлений и временные файлы по всему диску. Сначала покажу список с размерами, без вашего согласия ничего не удалится.</p>
  {:else}
    {#if view.busy}
      <p class="warn">На сервере ещё идёт предыдущая очистка. Подождите несколько минут и посчитайте заново.</p>
    {:else}
      <p>Занято {bytes(view.used)} из {bytes(view.size)}. {found || view.docker ? `Можно убрать до ${bytes(found + view.docker)}.` : 'Лишнего не нашлось.'}</p>
      {#if view.items.length}
        <section>
          {#each view.items as i (i.key)}
            <div class="item">
              <label>
                <input type="checkbox" bind:checked={on[i.key]} onchange={() => (asking = false)} />
                <span class="what"><b>{kinds[i.key]?.title ?? i.key}</b><span class="muted small">{kinds[i.key]?.about}</span></span>
              </label>
              <span class="mono size">{bytes(i.bytes)}</span>
              {#if i.details.length}
                <details class="small">
                  <summary>{i.key === 'unneeded' || i.key === 'containers' || i.key === 'snaps' || i.details.length === i.count ? 'Что именно' : 'Самые большие'}</summary>
                  <ul>{#each i.details as d}<li><span class="mono selectable">{d.name}</span><span class="mono">{bytes(d.bytes)}</span></li>{/each}</ul>
                </details>
              {/if}
            </div>
          {/each}
        </section>
        {#if asking}
          <div class="ask">
            <AlertTriangle size={14} />
            <span>Удалить без возможности вернуть? {picked.map((i) => kinds[i.key]?.title ?? i.key).join(', ')}.</span>
            <button class="btn sm" onclick={() => (asking = false)}>Отмена</button>
            <button class="btn sm danger" onclick={clean} disabled={!picked.length || !online}>Удалить</button>
          </div>
        {:else}
          <div class="foot">
            <span class="muted small">Сайты, базы и их данные не затрагиваются.</span>
            <span>{picked.length ? `Освободится примерно ${bytes(total)}` : 'Ничего не выбрано'}</span>
            <button class="btn sm primary" onclick={() => (asking = true)} disabled={!picked.length || scanning || !online}><Eraser size={13} /> Очистить</button>
          </div>
        {/if}
      {/if}

      {#if view.docker > 0 && docker}
        <div class="note">
          <span><b>Образы без контейнеров и кеш сборки Docker</b><span class="muted small">Чистятся отдельно, там можно выбрать каждый образ</span></span>
          <span class="mono size">{bytes(view.docker)}</span>
          <button class="btn sm" onclick={() => (app.tab = 'docker')}>Открыть Docker</button>
        </div>
      {/if}
      {#if view.volumes.length}
        <section>
          <b>Тома Docker без контейнеров</b>
          <p class="muted small">Сам я их не удаляю: в них могут быть данные остановленного сайта или базы.</p>
          <ul>{#each view.volumes as d}<li><span class="mono selectable">{d.name}</span><span class="mono">{bytes(d.bytes)}</span></li>{/each}</ul>
        </section>
      {/if}
      {#if view.held.length}
        <section>
          <b>Удалённые файлы, которые ещё держат программы</b>
          <p class="muted small">Место вернётся после перезапуска программы.</p>
          <ul>{#each view.held as d}<li><span class="mono selectable">{d.name}</span><span class="mono">{bytes(d.bytes)}</span></li>{/each}</ul>
        </section>
      {/if}

      {#if view.uses.length}
        <section>
          <b>Чем занято остальное</b>
          <p class="muted small">Это не мусор: удалять такое целиком нельзя, но здесь видно, куда ушло место.</p>
          <ul class="uses">
            {#each view.uses as u}
              <li><span>{useNames[u.kind] ?? dirNames[u.name] ?? 'Папка'}{#if u.name}<span class="mono muted small path">{u.name}</span>{/if}</span><span class="mono">{bytes(u.bytes)}</span></li>
              {#each u.details as d}<li class="sub muted small"><span class="mono selectable">{d.name}</span><span class="mono">{bytes(d.bytes)}</span></li>{/each}
            {/each}
          </ul>
          {#if view.no_folders}<p class="warn small">Не все папки удалось посчитать: диск отвечает слишком медленно.</p>{/if}
        </section>
      {/if}
    {/if}
  {/if}
</div>

<style>
  .head {
    display: flex;
    align-items: center;
    gap: 8px 10px;
    flex-wrap: wrap;
  }
  .head h3 {
    display: flex;
    align-items: center;
    gap: 8px;
    margin: 0;
    flex: 1;
  }
  p {
    margin: 8px 0 0;
    line-height: 1.45;
  }
  .small {
    font-size: 12px;
  }
  section {
    margin-top: 12px;
    padding-top: 12px;
    border-top: 1px solid var(--border);
  }
  section > p {
    margin-top: 2px;
  }
  .item {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    gap: 2px 12px;
    padding: 8px 0;
  }
  .item:first-child {
    padding-top: 0;
  }
  .item + .item {
    border-top: 1px solid var(--border);
  }
  .item label {
    display: flex;
    align-items: flex-start;
    gap: 10px;
    min-width: 0;
    cursor: pointer;
  }
  .item input {
    flex: none;
    margin-top: 3px;
  }
  .what,
  .note > span:first-child {
    display: flex;
    flex-direction: column;
    gap: 2px;
    min-width: 0;
  }
  .size {
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
  }
  details {
    grid-column: 1 / -1;
    margin-left: 26px;
  }
  summary {
    cursor: pointer;
    color: var(--text-2);
    width: fit-content;
  }
  ul {
    list-style: none;
    margin: 6px 0 0;
    padding: 0;
    max-height: 260px;
    overflow: auto;
  }
  ul.uses {
    max-height: none;
  }
  li {
    display: flex;
    justify-content: space-between;
    gap: 12px;
    padding: 3px 0;
  }
  li > span:first-child {
    min-width: 0;
    overflow-wrap: anywhere;
  }
  li > span:last-child {
    white-space: nowrap;
  }
  .path {
    margin-left: 8px;
  }
  li.sub {
    padding: 1px 0 1px 16px;
  }
  .note,
  .foot,
  .ask {
    display: flex;
    align-items: center;
    gap: 12px;
    margin-top: 12px;
    padding-top: 12px;
    border-top: 1px solid var(--border);
  }
  .note > span:first-child,
  .foot .muted,
  .ask span {
    flex: 1;
  }
  .ask {
    padding: 8px 10px;
    border: 1px solid var(--rose);
    border-radius: var(--radius);
    background: var(--rose-bg);
    font-size: 12.5px;
  }
  .ask :global(svg) {
    flex: none;
  }
</style>
