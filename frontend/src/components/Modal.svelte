<script lang="ts">
  import type { Snippet } from 'svelte';
  import { overlay } from '../lib/motion';
  let {
    title,
    danger = false,
    width = 520,
    onclose,
    children,
    footer,
  }: { title: string; danger?: boolean; width?: number; onclose?: () => void; children: Snippet; footer?: Snippet } = $props();

  function key(e: KeyboardEvent) {
    if (e.key === 'Escape' && onclose) onclose();
  }
</script>

<svelte:window onkeydown={key} />

<div class="host">
<div class="backdrop" use:overlay={'.modal'} role="presentation" onmousedown={(e) => e.target === e.currentTarget && onclose?.()}>
  <div class="modal pop-in" class:danger style="width:{width}px" role="dialog" aria-modal="true">
    <header>
      <h2>{title}</h2>
      {#if onclose}<button class="btn ghost icon" onclick={onclose} aria-label="Закрыть">✕</button>{/if}
    </header>
    <div class="body selectable">{@render children()}</div>
    {#if footer}
      <footer>{@render footer()}</footer>
    {/if}
  </div>
</div>
</div>

<style>
  .host {
    display: none; /* the dialog itself is moved to the end of the page */
  }
  .backdrop {
    position: fixed;
    inset: 0;
    background: rgba(5, 7, 12, 0.6);
    backdrop-filter: blur(6px);
    animation: backdrop-in 0.18s ease-out;
    display: flex;
    align-items: center;
    justify-content: center;
    z-index: 100;
  }
  /* WebView2 re-blurs the whole window on every frame that changes behind the
     dialog; a denser shade looks close and costs nothing. */
  :global(html[data-os='windows']) .backdrop {
    backdrop-filter: none;
    background: rgba(5, 7, 12, 0.72);
  }
  .modal {
    max-width: calc(100vw - 48px);
    max-height: calc(100vh - 64px);
    display: flex;
    flex-direction: column;
    background: var(--bg-1);
    border: 1px solid var(--border-strong);
    border-radius: var(--radius-l);
    box-shadow: var(--shadow);
    overflow: hidden;
  }
  .modal.danger {
    border-color: var(--rose);
  }
  header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 16px 20px 0;
  }
  .danger header h2 {
    color: var(--rose);
  }
  .body {
    padding: 14px 20px 18px;
    overflow: auto;
  }
  footer {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
    padding: 12px 20px 16px;
    border-top: 1px solid var(--border);
    background: var(--bg-2);
  }
</style>
