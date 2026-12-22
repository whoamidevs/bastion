<script lang="ts">
  import { api } from '../../lib/events';
  import { cf, listOf, query, depLabel, depClass, depEnded, when } from '../../lib/coolify';
  import { toast, errText } from '../../lib/state.svelte';
  import { RefreshCw, ScrollText, Ban, Undo2 } from 'lucide-svelte';

  // focus: a deployment to open at once (the one just started).
  let { server, uuid, focus = '' }: { server: string; uuid: string; focus?: string } = $props();

  type Dep = { deployment_uuid: string; status?: string; commit?: string; commit_message?: string; created_at?: string; updated_at?: string; force_rebuild?: boolean; is_webhook?: boolean; is_api?: boolean; rollback?: boolean; restart_only?: boolean };
  let deps = $state<Dep[] | null>(null);
  let total = $state(0);
  let take = $state(15);
  let err = $state('');
  let busy = $state(false);
  let open = $state('');
  let log = $state<{ status: string; text: string } | null>(null);
  let cancelling = $state('');
  // Earlier versions Coolify still has an image of.
  type Image = { tag: string; created_at?: string; is_current?: boolean };
  let images = $state<Image[] | null>(null);
  let showImages = $state(false);
  let back = $state('');
  let rolling = $state(false);
  async function toggleImages() {
    showImages = !showImages;
    if (!showImages) return;
    images = null;
    try {
      images = listOf(await cf(server, 'GET', `/applications/${uuid}/rollback-images`), 'images');
    } catch (e) {
      showImages = false;
      toast('error', errText(e), 9000);
    }
  }
  async function rollback(tag: string) {
    rolling = true;
    try {
      const r = await cf<any>(server, 'POST', `/applications/${uuid}/rollback`, { commit: tag });
      toast('ok', 'Возвращаю прежнюю версию.');
      back = '';
      showImages = false;
      await load(true);
      if (r?.deployment_uuid) {
        open = '';
        show(r.deployment_uuid);
      }
    } catch (e) {
      toast('error', errText(e), 10000);
    } finally {
      rolling = false;
    }
  }

  async function load(quiet = false) {
    if (!quiet) busy = true;
    try {
      const r = await cf(server, 'GET', `/deployments/applications/${uuid}` + query({ skip: 0, take }));
      deps = listOf(r, 'deployments');
      total = typeof r?.count === 'number' ? r.count : deps.length;
      err = '';
    } catch (e) {
      if (!quiet) err = errText(e);
    } finally {
      busy = false;
    }
  }
  async function loadLog() {
    const id = open;
    if (!id) return;
    try {
      const d = await api.CoolifyDeployLog(server, id);
      if (open === id) log = { status: d.status, text: d.log || '(Coolify пока ничего не написал)' };
    } catch (e) {
      if (open === id) log = { status: 'failed', text: errText(e) };
    }
  }
  function show(id: string) {
    if (open === id) {
      open = '';
      return;
    }
    open = id;
    log = null;
    void loadLog();
  }
  async function cancel(d: Dep) {
    cancelling = d.deployment_uuid;
    try {
      await cf(server, 'POST', `/deployments/${d.deployment_uuid}/cancel`);
      toast('ok', 'Деплой отменён.');
      await load(true);
    } catch (e) {
      toast('error', errText(e), 9000);
    } finally {
      cancelling = '';
    }
  }
  function how(d: Dep) {
    return [d.rollback ? 'откат' : '', d.restart_only ? 'только перезапуск' : '', d.force_rebuild ? 'без кэша' : '', d.is_webhook ? 'по push' : d.is_api ? 'через API' : 'вручную'].filter(Boolean).join(' · ');
  }

  $effect(() => {
    void uuid;
    void take;
    void load();
  });
  // Open the deployment that was just started, once: closing it must stick.
  let focused = '';
  $effect(() => {
    if (focus && focus !== focused) {
      focused = focus;
      open = focus;
      log = null;
      void loadLog();
    }
  });
  // While something is building, keep the list and the open log fresh.
  $effect(() => {
    const t = setInterval(() => {
      const running = (deps ?? []).some((d) => !depEnded(d.status));
      if (running || (open && !depEnded(log?.status))) {
        void load(true);
        if (open && !depEnded(log?.status)) void loadLog();
      }
    }, 5000);
    return () => clearInterval(t);
  });
</script>

<div class="cf-bar">
  <span class="muted small">{total ? `Всего деплоев: ${total}` : ''}</span>
  <span class="grow"></span>
  <button class="btn sm ghost" class:active={showImages} onclick={toggleImages}><Undo2 size={13} /> вернуть прежнюю версию</button>
  <button class="btn sm ghost" onclick={() => load()} disabled={busy}><RefreshCw size={13} class={busy ? 'spin' : ''} /> обновить</button>
</div>
{#if showImages}
  <div class="cf-box" style="padding:8px 12px">
    {#if !images}<div class="cf-spin"></div>
    {:else if images.filter((i) => !i.is_current).length === 0}<p class="muted">Прежних версий не сохранилось. Сколько их хранить, задаётся в настройках приложения.</p>
    {:else}
      <table class="table compact"><tbody>
        {#each images as i (i.tag)}
          <tr>
            <td class="mono">{i.tag.slice(0, 16)}</td><td class="muted">{when(i.created_at)}</td>
            <td class="cf-actions">{#if i.is_current}<span class="pill mint">сейчас работает</span>{:else}<button class="btn sm ghost" onclick={() => (back = i.tag)} disabled={rolling}>вернуть</button>{/if}</td>
          </tr>
          {#if back === i.tag}<tr><td colspan="3"><div class="cf-confirm calm"><span>Запустить версию {i.tag.slice(0, 16)} вместо работающей? База и файлы не меняются.</span><button class="btn sm" onclick={() => (back = '')}>Отмена</button><button class="btn sm primary" onclick={() => rollback(i.tag)} disabled={rolling}>Вернуть</button></div></td></tr>{/if}
        {/each}
      </tbody></table>
    {/if}
  </div>
{/if}
{#if err}
  <p class="bad small selectable" style="white-space:pre-wrap">{err}</p>
{:else if !deps}
  <div class="cf-spin"></div>
{:else if deps.length === 0}
  <p class="muted">Деплоев ещё не было.</p>
{:else}
  <div class="table-wrap">
    <table class="table compact">
      <thead><tr><th>Когда</th><th>Итог</th><th>Версия</th><th>Как запущен</th><th></th></tr></thead>
      <tbody>
        {#each deps as d (d.deployment_uuid)}
          <tr>
            <td class="cf-nowrap">{when(d.created_at)}</td>
            <td class="cf-nowrap"><span class="pill {depClass(d.status)}">{depLabel(d.status)}</span></td>
            <td>{#if d.commit}<span class="mono">{d.commit === 'HEAD' ? 'последний коммит' : d.commit.slice(0, 8)}</span>{/if}{#if d.commit_message}<div class="muted small">{d.commit_message.split('\n')[0]}</div>{/if}</td>
            <td class="muted small">{how(d)}</td>
            <td class="cf-actions"><div class="cf-acts">
              {#if !depEnded(d.status)}
                <button class="btn sm ghost" onclick={() => cancel(d)} disabled={cancelling === d.deployment_uuid}><Ban size={13} /> отменить</button>
              {/if}
              <button class="btn sm ghost" class:active={open === d.deployment_uuid} onclick={() => show(d.deployment_uuid)}><ScrollText size={13} /> ход</button>
            </div></td>
          </tr>
          {#if open === d.deployment_uuid}
            <tr><td colspan="5">
              <div class="cf-box">
                {#if !log}<div class="cf-spin"></div>{:else}<pre class="cf-pre selectable">{log.text}</pre>{/if}
              </div>
            </td></tr>
          {/if}
        {/each}
      </tbody>
    </table>
  </div>
  {#if total > deps.length}
    <button class="btn sm ghost" style="margin-top:8px" onclick={() => (take += 20)} disabled={busy}>показать ещё</button>
  {/if}
{/if}

<style>
  .small {
    font-size: 12px;
  }
  .btn.active {
    color: var(--accent);
  }
</style>
