<script lang="ts">
  // Plain-language explanation: a few labelled paragraphs with an icon each.
  // Empty items are skipped, so callers can pass optional fields as is.
  import { HelpCircle, Target, ArrowRightLeft, AlertTriangle, Wrench, CheckCircle2 } from 'lucide-svelte';

  type Tone = 'what' | 'why' | 'changes' | 'risk' | 'how' | 'ok';
  let { items, compact = false }: { items: { tone: Tone; label: string; text?: string }[]; compact?: boolean } = $props();

  const icons = { what: HelpCircle, why: Target, changes: ArrowRightLeft, risk: AlertTriangle, how: Wrench, ok: CheckCircle2 };
  const shown = $derived(items.filter((i) => i.text && i.text.trim()));
</script>

{#if shown.length}
  <div class="explain" class:compact>
    {#each shown as it (it.label)}
      {@const Icon = icons[it.tone]}
      <section class="item {it.tone}">
        <span class="ico"><Icon size={compact ? 14 : 16} /></span>
        <div class="body">
          <h4>{it.label}</h4>
          <p class="selectable">{it.text}</p>
        </div>
      </section>
    {/each}
  </div>
{/if}

<style>
  .explain {
    display: grid;
    gap: 12px;
  }
  .explain.compact {
    gap: 10px;
  }
  .item {
    display: grid;
    grid-template-columns: 28px minmax(0, 1fr);
    gap: 10px;
    align-items: start;
  }
  .compact .item {
    grid-template-columns: 22px minmax(0, 1fr);
    gap: 8px;
  }
  .ico {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 28px;
    height: 28px;
    border-radius: 8px;
    background: var(--sky-bg);
    color: var(--sky);
  }
  .compact .ico {
    width: 22px;
    height: 22px;
    border-radius: 6px;
  }
  .why .ico {
    background: var(--violet-bg);
    color: var(--violet);
  }
  .changes .ico {
    background: var(--accent-bg);
    color: var(--accent);
  }
  .risk .ico {
    background: var(--amber-bg);
    color: var(--amber);
  }
  .how .ico {
    background: var(--accent-bg);
    color: var(--accent);
  }
  .ok .ico {
    background: var(--mint-bg);
    color: var(--mint);
  }
  h4 {
    font-size: 12px;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--text-3);
    margin: 0 0 3px;
  }
  p {
    margin: 0;
    color: var(--text);
    line-height: 1.5;
    max-width: 75ch;
  }
  .compact p {
    font-size: 13px;
  }
</style>
