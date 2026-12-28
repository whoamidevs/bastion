<script lang="ts">
  // "Очистка места" on the Docker tab: finds what no container needs, shows it
  // with sizes and deletes only what is ticked. Volumes are never touched.
  import { onDestroy } from 'svelte';
  import type { desktop } from '../../wailsjs/go/models';
  import { api } from '../lib/events';
  import { app, errText, toast } from '../lib/state.svelte';
  import { bytes } from '../lib/format';
  import { cleanups, startCleanup } from '../lib/cleanup.svelte';
  import { Eraser, Search, X, AlertTriangle } from 'lucide-svelte';

  let { serverID, blocked = false, onDone }: { serverID: string; blocked?: boolean; onDone: () => void } = $props();

  let view = $state<desktop.CleanupView | null>(null);
  let scanning = $state(false);
  let asking = $state(false);
  let keep = $state(3);
  let cache = $state(true);
  // Unticked by the user, or left alone from the start.
  let skip = $state<Record<string, boolean>>({});
  const cleaning = $derived(!!cleanups[serverID]?.busy);
  const result = $derived(cleanups[serverID]?.result);

  const repoKey = (container: string, repo: string) => `${container}/${repo}`;
  const plan = (r: desktop.CleanupRegistry) => r.plans.find((p) => p.keep === keep)?.repos ?? [];
  const picked = (r: desktop.CleanupRegistry) => plan(r).filter((x) => !skip[repoKey(r.container, x.repo)]);
  const small = 1_000_000; // leftovers below this are not worth a line

  const images = $derived((view?.images ?? []).filter((im) => !skip[im.id]));
  const registries = $derived(
    (view?.registries ?? [])
      .map((r) => ({ container: r.container, repos: picked(r), garbage: r.garbage >= small && !skip[r.container] ? r.garbage : 0 }))
      .filter((r) => r.repos.length || r.garbage),
  );
  const cacheOn = $derived(cache && (view?.cache ?? 0) > 0);
  const total = $derived(
    images.reduce((n, im) => n + im.bytes, 0) + (cacheOn ? view!.cache : 0) + registries.reduce((n, r) => n + r.garbage + r.repos.reduce((m, x) => m + x.bytes, 0), 0),
  );
  const any = $derived(images.length > 0 || cacheOn || registries.length > 0);
  const nothing = $derived(!!view && !view.images_err && !view.images.length && !view.cache && !view.registries.some((r) => r.garbage >= small || r.plans.some((p) => p.repos.length)));

  function plural(n: number, one: string, few: string, many: string) {
    const a = n % 10;
    const b = n % 100;
    return `${n} ${a === 1 && b !== 11 ? one : a >= 2 && a <= 4 && (b < 12 || b > 14) ? few : many}`;
  }
  const versions = (n: number, one = 'версия') => plural(n, one, 'версии', 'версий');
  const summary = $derived(
    [
      ...registries.flatMap((r) => r.repos.map((x) => `${x.repo}: ${versions(x.remove.length + x.untagged)}`)),
      images.length ? plural(images.length, 'образ без контейнеров', 'образа без контейнеров', 'образов без контейнеров') : '',
      cacheOn ? 'кеш сборки' : '',
      registries.some((r) => r.garbage) ? 'остатки удалённых версий' : '',
    ]
      .filter(Boolean)
      .join(', '),
  );

  async function scan() {
    scanning = true;
    asking = false;
    delete cleanups[serverID];
    try {
      const v = await api.DockerCleanupScan(serverID);
      skip = Object.fromEntries(v.images.filter((im) => im.hold).map((im) => [im.id, true]));
      view = v;
    } catch (e) {
      toast('error', errText(e), 9000);
    } finally {
      scanning = false;
    }
  }

  function clean() {
    asking = false;
    const req = {
      images: images.flatMap((im) => (im.refs.length ? im.refs : [im.id])),
      cache: cacheOn,
      keep,
      registries: registries.map((r) => ({ container: r.container, repos: r.repos.map((x) => ({ repo: x.repo, tags: x.remove })) })),
    };
    view = null;
    void startCleanup(serverID, serverID, 'Docker', () => api.DockerCleanup(serverID, req as unknown as desktop.CleanupRequest), () => {
      if (!alive) return false;
      onDone();
      return true;
    });
  }
  // The cleanup goes on when the user leaves the tab; its end is a toast then.
  let alive = true;
  onDestroy(() => (alive = false));

  function everywhere() {
    app.ask = 'junk';
    app.tab = 'stats';
  }

  function toggle(key: string) {
    skip[key] = !skip[key];
    asking = false;
  }
</script>

<div class="card dc fade-in">
  <div class="head">
    <h3><Eraser size={15} /> Очистка места в Docker</h3>
    {#if view && !cleaning}
      <button class="btn sm ghost" onclick={scan} disabled={scanning}>{scanning ? 'Считаю…' : 'посчитать заново'}</button>
      <button class="btn sm ghost icon" title="Закрыть" onclick={() => ((view = null), (asking = false))}><X size={13} /></button>
    {:else if !cleaning}
      <button class="btn sm" onclick={scan} disabled={scanning || blocked}><Search size={13} /> {scanning ? 'Считаю…' : 'Найти лишнее'}</button>
    {/if}
  </div>

  {#if cleaning}
    <p class="muted pulse">Удаляю… Это может занять несколько минут. Сайты продолжают работать.</p>
  {:else if result}
    <p>{result.freed > 0 ? `Готово, освободилось ${bytes(result.freed)}.` : result.errors.length ? 'Место не освободилось.' : 'Готово. Свободного места заметно не прибавилось.'}</p>
    {#each result.errors as e}<p class="bad small selectable">{e}</p>{/each}
  {:else if !view}
    <p class="muted small">Старые версии и образы, которые не нужны ни одному контейнеру. Сначала покажу список с размерами, без вашего согласия ничего не удалится.</p>
  {:else}
    {#if view.images_err}<p class="warn small">Docker не смог посчитать образы, поэтому их в списке нет.</p>{/if}
    {#if view.busy}<p class="warn">На сервере ещё идёт предыдущая очистка. Подождите несколько минут и посчитайте заново.</p>
    {:else if nothing}<p class="muted">Лишнего нет: всё, что лежит в Docker, используется.</p>{/if}

    {#if !view.busy}
    {#each view.registries as r (r.container)}
      {#if r.garbage >= small || r.plans.some((p) => p.repos.length)}
        <section>
          <div class="sechead">
            <b>Старые версии в хранилище образов</b>
            <span class="muted small">контейнер <span class="mono">{r.container}</span>, всего {bytes(r.total)}</span>
            <label class="keep small">Оставлять последних
              <select bind:value={keep} onchange={() => (asking = false)}>{#each r.plans as p}<option value={p.keep}>{p.keep}</option>{/each}</select>
            </label>
          </div>
          {#each plan(r) as x (x.repo)}
            {@const key = repoKey(r.container, x.repo)}
            <div class="item">
              <label>
                <input type="checkbox" checked={!skip[key]} onchange={() => toggle(key)} />
                <span class="what">
                  <span class="mono name">{x.repo}</span>
                  <span class="muted small">Останутся: <span class="mono">{x.kept.join(', ')}</span></span>
                </span>
              </label>
              <span class="mono size">{bytes(x.bytes)}</span>
              <details class="small">
                <summary>Удалить {versions(x.remove.length + x.untagged, 'версию')}</summary>
                {#if x.remove.length}<p class="mono selectable tags">{x.remove.join(', ')}</p>{/if}
                {#if x.untagged}<p class="muted">{x.remove.length ? 'И ещё ' : ''}{plural(x.untagged, 'сборка', 'сборки', 'сборок')} без тега: тег уже указывает на более новую.</p>{/if}
              </details>
            </div>
          {:else}
            <p class="muted small">Лишних версий нет.</p>
          {/each}
          {#if r.garbage >= small}
            <div class="item">
              <label>
                <input type="checkbox" checked={!skip[r.container] || picked(r).length > 0} disabled={picked(r).length > 0} onchange={() => toggle(r.container)} />
                <span class="what"><span>Остатки удалённых версий</span><span class="muted small">Файлы, на которые уже ничего не ссылается</span></span>
              </label>
              <span class="mono size">{bytes(r.garbage)}</span>
            </div>
          {/if}
          <p class="muted small note">Версии, у которых есть контейнер на этом сервере, и тег latest остаются всегда. Если образы отсюда берут другие серверы, проверьте, что их версии есть среди оставшихся.</p>
        </section>
      {/if}
    {/each}

    {#if view.images.length}
      <section>
        <div class="sechead"><b>Образы без контейнеров</b></div>
        {#each view.images as im (im.id)}
          <div class="item">
            <label>
              <input type="checkbox" checked={!skip[im.id]} onchange={() => toggle(im.id)} />
              <span class="what">
                <span class="mono name">{im.refs.join(', ') || `без имени · ${im.id.replace('sha256:', '').slice(0, 12)}`}</span>
                {#if im.hold === 'coolify'}<span class="muted small">Служебный образ Coolify: он скачает его снова при следующем деплое</span>
                {:else if im.hold === 'fresh'}<span class="muted small">Появился только что: возможно, его контейнер ещё запускается</span>{/if}
              </span>
            </label>
            <span class="mono size">{bytes(im.bytes)}</span>
          </div>
        {/each}
      </section>
    {/if}

    {#if view.cache > 0}
      <section>
        <div class="item">
          <label>
            <input type="checkbox" bind:checked={cache} onchange={() => (asking = false)} />
            <span class="what"><span>Кеш сборки</span><span class="muted small">Следующая сборка пройдёт дольше обычного, потом кеш появится снова</span></span>
          </label>
          <span class="mono size">{bytes(view.cache)}</span>
        </div>
      </section>
    {/if}

    {#if !nothing}
      {#if asking}
        <div class="ask">
          <AlertTriangle size={14} />
          <span>Удалить без возможности вернуть? {summary}.{registries.length ? ' Хранилище образов остановится на время очистки: не запускайте в это время деплой.' : ''}</span>
          <button class="btn sm" onclick={() => (asking = false)}>Отмена</button>
          <button class="btn sm danger" onclick={clean} disabled={!any || blocked}>Удалить</button>
        </div>
      {:else}
        <div class="foot">
          <span class="muted small">Данные сайтов и баз (тома) и сами контейнеры не затрагиваются.</span>
          <span>{any ? `Освободится примерно ${bytes(total)}` : 'Ничего не выбрано'}</span>
          <button class="btn sm primary" onclick={() => (asking = true)} disabled={!any || scanning || blocked}><Eraser size={13} /> Очистить</button>
        </div>
      {/if}
    {/if}
    {/if}
  {/if}
  <p class="muted small else">Здесь только Docker. Логи, кеши и остальной диск: <button class="link" onclick={everywhere}>найти лишнее на всём сервере</button></p>
</div>

<style>
  .head,
  .sechead {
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
  .dc p {
    margin: 8px 0 0;
    line-height: 1.45;
  }
  .small {
    font-size: 12px;
  }
  .dc .else {
    margin-top: 12px;
  }
  .link {
    padding: 0;
    color: var(--accent);
    text-decoration: underline;
  }
  section {
    margin: 14px 0 0;
    padding-top: 12px;
    border-top: 1px solid var(--border);
  }
  .keep {
    display: flex;
    align-items: center;
    gap: 8px;
    margin-left: auto;
  }
  .keep select {
    width: auto;
  }
  .item {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    gap: 2px 12px;
    padding: 8px 0;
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
  .what {
    display: flex;
    flex-direction: column;
    gap: 2px;
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .name {
    font-weight: 600;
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
  .tags {
    max-height: 120px;
    overflow: auto;
    overflow-wrap: anywhere;
  }
  .foot,
  .ask {
    display: flex;
    align-items: center;
    gap: 10px;
    margin-top: 14px;
    padding-top: 12px;
    border-top: 1px solid var(--border);
  }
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
