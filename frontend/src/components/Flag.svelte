<script lang="ts" module>
  // Flags are SVG files, loaded on demand: Windows does not draw flag emoji
  // (it shows two letters instead), so emoji cannot be used.
  const files = import.meta.glob('/node_modules/country-flag-icons/3x2/*.svg', { query: '?url', import: 'default' }) as Record<
    string,
    () => Promise<string>
  >;
  const urls = new Map<string, Promise<string | null>>();
  const names = (() => {
    try {
      return new Intl.DisplayNames(['ru'], { type: 'region' });
    } catch {
      return null;
    }
  })();

  function load(cc: string): Promise<string | null> {
    let p = urls.get(cc);
    if (!p) {
      const f = files[`/node_modules/country-flag-icons/3x2/${cc}.svg`];
      p = f ? f().catch(() => null) : Promise.resolve(null);
      urls.set(cc, p);
    }
    return p;
  }

  // Shorter forms people actually use, so names fit in narrow cards.
  const short: Record<string, string> = { US: 'США', GB: 'Великобритания', AE: 'ОАЭ', CF: 'ЦАР', DO: 'Доминикана', BA: 'Босния и Герцеговина', HK: 'Гонконг', MO: 'Макао', KR: 'Южная Корея', KP: 'КНДР' };

  /** Country name in Russian: "DE" → "Германия". */
  export function countryName(cc?: string | null): string {
    if (!cc) return '';
    const up = cc.toUpperCase();
    if (short[up]) return short[up];
    try {
      return names?.of(cc.toUpperCase()) ?? cc.toUpperCase();
    } catch {
      return cc.toUpperCase();
    }
  }
</script>

<script lang="ts">
  let { cc, size = 14, title }: { cc?: string | null; size?: number; title?: string } = $props();
  const code = $derived((cc ?? '').toUpperCase());
  let src = $state<string | null>(null);

  $effect(() => {
    const c = code;
    src = null;
    if (c.length !== 2) return;
    load(c).then((u) => {
      if (code === c) src = u;
    });
  });
</script>

{#if code.length === 2}
  <span class="flag" style="height:{size}px;width:{Math.round(size * 1.5)}px" title={title ?? countryName(code)} aria-label={countryName(code)}>
    {#if src}<img {src} alt="" draggable="false" />{:else}<span class="cc">{code}</span>{/if}
  </span>
{/if}

<style>
  .flag {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex: none;
    border-radius: 2px;
    overflow: hidden;
    vertical-align: -2px;
    box-shadow: 0 0 0 1px var(--border);
    background: var(--bg-3, var(--bg-2));
  }
  img {
    width: 100%;
    height: 100%;
    object-fit: cover;
    display: block;
  }
  .cc {
    font-size: 8px;
    font-weight: 600;
    color: var(--text-3);
    letter-spacing: 0.02em;
  }
</style>
