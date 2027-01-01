<script lang="ts">
  let {
    values = [] as number[],
    max = 0,
    color = 'var(--accent)',
    height = 36,
    fill = true,
    width = 240,
  }: { values?: number[]; max?: number; color?: string; height?: number; fill?: boolean; width?: number } = $props();

  const w = $derived(width);
  const h = $derived(height);
  const data = $derived((values ?? []).slice(-120));
  const top = $derived(max > 0 ? max : Math.max(1, ...data));

  function path(): string {
    if (data.length === 0) return '';
    const n = data.length;
    const step = n > 1 ? w / (n - 1) : w;
    return data
      .map((v, i) => {
        const x = n > 1 ? i * step : w;
        const y = h - 2 - (Math.min(v, top) / top) * (h - 4);
        return `${i === 0 ? 'M' : 'L'}${x.toFixed(1)},${y.toFixed(1)}`;
      })
      .join(' ');
  }
  const d = $derived(path());
  const area = $derived(d ? `${d} L${w},${h} L${data.length > 1 ? 0 : w},${h} Z` : '');
  const gid = `g${Math.random().toString(36).slice(2, 8)}`;
</script>

<svg class="reveal" viewBox="0 0 {w} {h}" preserveAspectRatio="none" style="width:100%;height:{h}px;display:block">
  <defs>
    <linearGradient id={gid} x1="0" y1="0" x2="0" y2="1">
      <stop offset="0" stop-color={color} stop-opacity="0.35" />
      <stop offset="1" stop-color={color} stop-opacity="0" />
    </linearGradient>
  </defs>
  {#if fill && area}
    <path d={area} fill="url(#{gid})" />
  {/if}
  {#if d}
    <path {d} fill="none" stroke={color} stroke-width="1.6" stroke-linejoin="round" stroke-linecap="round" vector-effect="non-scaling-stroke" />
  {/if}
</svg>
