<script lang="ts">
  import { toast, errText } from '../lib/state.svelte';
  import { api } from '../lib/events';
  import { ClipboardSetText } from '../../wailsjs/runtime/runtime';
  import Modal from './Modal.svelte';
  import { Copy } from 'lucide-svelte';

  // A ready-to-post description of a problem: system, service status, the last
  // log lines, failed services, memory and disk. Copied to the clipboard.
  let { serverId, unit = '', onclose }: { serverId: string; unit?: string; onclose: () => void } = $props();
  let mask = $state(true);
  let text = $state('');
  let busy = $state(false);
  let error = $state('');

  async function build() {
    busy = true;
    error = '';
    try {
      text = await api.IssueBundle(serverId, unit, mask);
      toast('ok', 'Скопировано — вставьте в чат, форум или письмо', 5000);
    } catch (e) {
      error = errText(e);
    } finally {
      busy = false;
    }
  }
  $effect(() => {
    void mask;
    void build();
  });
  async function copyAgain() {
    try {
      await ClipboardSetText(text);
      toast('ok', 'Скопировано');
    } catch {
      await navigator.clipboard?.writeText(text);
    }
  }
</script>

<Modal title={unit ? `Описание проблемы с ${unit}` : 'Описание проблемы на сервере'} width={760} {onclose}>
  <p class="muted small">То, что первым делом просят, когда задаёшь вопрос: система, статус сервиса, последние строки лога, упавшие сервисы, память и диски. Текст уже в буфере обмена.</p>
  <label class="mask"><input type="checkbox" bind:checked={mask} /> Скрыть IP-адреса и имя сервера (для публичного форума)</label>
  {#if error}<p class="bad">{error}</p>{/if}
  <pre class="out selectable" class:dim={busy}>{text || 'Собираю…'}</pre>
  {#snippet footer()}
    <button class="btn" onclick={onclose}>Закрыть</button>
    <button class="btn primary" onclick={copyAgain} disabled={!text || busy}><Copy size={14} /> Скопировать ещё раз</button>
  {/snippet}
</Modal>

<style>
  .small {
    font-size: 12.5px;
  }
  .mask {
    display: flex;
    gap: 8px;
    align-items: center;
    margin: 10px 0;
    font-size: 13px;
  }
  .out {
    max-height: 50vh;
    overflow: auto;
    margin: 0;
    padding: 10px 12px;
    background: var(--bg);
    border: 1px solid var(--border);
    border-radius: var(--radius-s);
    font-size: 11.5px;
    line-height: 1.45;
    white-space: pre-wrap;
    word-break: break-word;
  }
  .dim {
    opacity: 0.5;
  }
</style>
