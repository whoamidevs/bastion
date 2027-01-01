<script lang="ts">
  import { scoreColor } from '../lib/format';
  let { score = 0, size = 150, label = 'security score', sub = '' }: { score?: number; size?: number; label?: string; sub?: string } = $props();
  const r = $derived(size / 2 - 9);
  const c = $derived(2 * Math.PI * r);
  const s = $derived(Math.max(0, Math.min(100, score)));
  const dash = $derived((s / 100) * c);
  const col = $derived(scoreColor(s));
</script>

<div class="ring" style="width:{size}px;height:{size}px">
  <svg viewBox="0 0 {size} {size}">
    <circle cx={size / 2} cy={size / 2} {r} fill="none" stroke="var(--bg-3)" stroke-width="9" />
    <circle
      cx={size / 2}
      cy={size / 2}
      {r}
      fill="none"
      stroke={col}
      stroke-width="9"
      stroke-linecap="round"
      stroke-dasharray="{dash} {c}"
      transform="rotate(-90 {size / 2} {size / 2})"
      class="arc"
      style="--empty:0 {c}"
    />
  </svg>
  <div class="center">
    <div class="num" style="color:{col}">{s}</div>
    <div class="lbl">{label}</div>
    {#if sub}<div class="sub">{sub}</div>{/if}
  </div>
</div>

<style>
  .arc {
    transition: stroke-dasharray 0.8s var(--ease), stroke 0.4s;
    animation: fill 0.9s var(--ease);
  }
  @keyframes fill {
    from {
      stroke-dasharray: var(--empty);
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .arc {
      animation: none;
    }
  }
  .ring {
    position: relative;
    display: inline-block;
  }
  svg {
    width: 100%;
    height: 100%;
  }
  .center {
    position: absolute;
    inset: 0;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    text-align: center;
  }
  .num {
    font-size: 34px;
    font-weight: 700;
    letter-spacing: -0.03em;
    line-height: 1;
  }
  .lbl {
    font-size: 11px;
    color: var(--text-3);
    text-transform: uppercase;
    letter-spacing: 0.08em;
    margin-top: 6px;
  }
  .sub {
    font-size: 12px;
    color: var(--text-2);
    margin-top: 2px;
  }
</style>
