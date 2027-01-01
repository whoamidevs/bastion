<script lang="ts">
  import { onMount } from 'svelte';
  import { app, errText } from '../lib/state.svelte';
  import { api } from '../lib/events';
  import { errLines } from '../lib/format';
  import { noteLines } from '../lib/notes';
  import type { desktop } from '../../wailsjs/go/models';
  import { BrowserOpenURL, EventsOn } from '../../wailsjs/runtime/runtime';
  import Modal from './Modal.svelte';
  import { Download } from 'lucide-svelte';

  // Offers a newer version: install it now or put it off. Put off, it stays
  // in the sidebar and is offered again at the next start.
  let { update, onclose }: { update: desktop.UpdateInfo; onclose: () => void } = $props();
  let busy = $state(false);
  let progress = $state({ done: 0, total: 0, installing: false });
  let error = $state<{ msg: string; raw: string } | null>(null);
  let cancelled = false;

  onMount(() => EventsOn('update:progress', (p: typeof progress) => (progress = p)));

  const notes = $derived(noteLines(update.notes));
  const percent = $derived(progress.total ? Math.floor((progress.done / progress.total) * 100) : 0);
  const mb = (n: number) => (n / 1e6).toFixed(n < 1e7 ? 1 : 0).replace('.', ',');

  async function install() {
    busy = true;
    cancelled = false;
    error = null;
    progress = { done: 0, total: update.size, installing: false };
    try {
      await api.InstallUpdate();
      progress.installing = true; // the app closes in a moment
    } catch (e) {
      busy = false;
      if (!cancelled) error = errLines(errText(e));
    }
  }
  function cancel() {
    cancelled = true;
    void api.CancelUpdate();
  }
</script>

<Modal title="Вышла новая версия Bastion Terminal" width={560} onclose={busy ? undefined : onclose}>
  <p>Версия <b>{update.version}</b>, у вас сейчас {app.info?.version}. Серверы и настройки останутся на месте.</p>
  {#if notes.length}
    <div class="notes">
      {#each notes as l}
        <p class:item={l.item}>{#each l.parts as p}{#if p.bold}<b>{p.text}</b>{:else}{p.text}{/if}{/each}</p>
      {/each}
    </div>
  {/if}
  {#if busy}
    <div class="track"><div class="fill" style="transform:translateX({(progress.installing ? 100 : percent) - 100}%)"></div></div>
    <p class="muted small">{progress.installing ? 'Устанавливаю. Bastion Terminal закроется и откроется снова сам.' : `Скачиваю: ${mb(progress.done)} из ${mb(progress.total)} МБ`}</p>
  {:else if error}
    <p class="bad" title={error.raw}>{error.msg}</p>
  {:else}
    <p class="muted small">Bastion Terminal скачает {mb(update.size)} МБ, закроется и откроется снова сам. Подключения к серверам и открытые терминалы при этом закроются.</p>
  {/if}
  {#snippet footer()}
    {#if busy}
      <button class="btn" onclick={cancel} disabled={progress.installing}>Отмена</button>
    {:else}
      {#if update.page}<button class="btn ghost page" onclick={() => BrowserOpenURL(update.page)}>Страница на GitHub</button>{/if}
      <button class="btn" onclick={onclose}>Позже</button>
      <button class="btn primary" onclick={install}><Download size={14} /> {error ? 'Попробовать ещё раз' : 'Обновить'}</button>
    {/if}
  {/snippet}
</Modal>

<style>
  .notes {
    max-height: 38vh;
    overflow: auto;
    margin: 12px 0;
    padding: 10px 14px;
    background: var(--bg);
    border: 1px solid var(--border);
    border-radius: var(--radius-s);
    font-size: 13px;
    line-height: 1.5;
  }
  .notes p {
    margin: 0 0 8px;
  }
  .notes p:last-child {
    margin-bottom: 0;
  }
  .notes .item {
    display: list-item;
    list-style: disc;
    margin-left: 18px;
  }
  .small {
    font-size: 12.5px;
  }
  .track {
    height: 6px;
    margin: 14px 0 8px;
    border-radius: 999px;
    background: var(--bg-3);
    overflow: hidden;
  }
  .fill {
    height: 100%;
    background: var(--accent);
    transition: transform 0.2s linear;
  }
  .page {
    margin-right: auto;
  }
</style>
