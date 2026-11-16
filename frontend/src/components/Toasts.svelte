<script lang="ts">
  import { app } from '../lib/state.svelte';
</script>

<div class="toasts">
  {#each app.toasts as t (t.id)}
    <div class="toast {t.kind} fade-in">
      <span class="dot"></span>
      <span class="text selectable">{t.text}</span>
      <button class="btn ghost icon sm" onclick={() => (app.toasts = app.toasts.filter((x) => x.id !== t.id))}>✕</button>
    </div>
  {/each}
</div>

<style>
  .toasts {
    position: fixed;
    right: 18px;
    bottom: 18px;
    display: flex;
    flex-direction: column;
    gap: 8px;
    z-index: 200;
    max-width: 440px;
  }
  .toast {
    display: flex;
    align-items: flex-start;
    gap: 10px;
    padding: 10px 12px;
    border-radius: var(--radius);
    background: var(--bg-2);
    border: 1px solid var(--border-strong);
    box-shadow: var(--shadow-soft);
    font-size: 13px;
  }
  .dot {
    width: 8px;
    height: 8px;
    border-radius: 50%;
    margin-top: 6px;
    background: var(--accent);
    flex: none;
  }
  .ok .dot {
    background: var(--mint);
  }
  .warn .dot {
    background: var(--amber);
  }
  .error .dot {
    background: var(--rose);
  }
  .text {
    flex: 1;
    overflow-wrap: anywhere;
  }
</style>
