<script lang="ts">
  let {
    label,
    value = 0,
    detail = '',
    color,
  }: { label: string; value?: number; detail?: string; color?: string } = $props();
  const v = $derived(Math.max(0, Math.min(100, value ?? 0)));
  const col = $derived(color ?? (v >= 90 ? 'var(--rose)' : v >= 70 ? 'var(--amber)' : 'var(--accent)'));
</script>

<div class="meter">
  <div class="head">
    <span class="label">{label}</span>
    <span class="detail muted">{detail}</span>
    <span class="val mono" style="color:{col}">{v.toFixed(0)}%</span>
  </div>
  <div class="track"><div class="bar grow-in" style="transform:translateX({v - 100}%);background:{col}"></div></div>
</div>

<style>
  .meter {
    display: flex;
    flex-direction: column;
    gap: 5px;
  }
  .head {
    display: flex;
    align-items: baseline;
    gap: 10px;
    font-size: 12.5px;
  }
  .label {
    font-weight: 600;
    min-width: 48px;
  }
  .detail {
    flex: 1;
    font-size: 12px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .val {
    font-weight: 600;
    font-size: 12.5px;
  }
  .track {
    height: 6px;
    border-radius: 999px;
    background: var(--bg-3);
    overflow: hidden;
  }
  .bar {
    height: 100%;
    border-radius: 999px;
    transition: transform 0.6s var(--ease), background 0.3s;
  }
</style>
