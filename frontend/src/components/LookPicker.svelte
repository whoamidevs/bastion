<script lang="ts">
  import { app, setLook } from '../lib/state.svelte';
  import { SKINS, ACCENTS, type Base } from '../lib/look';
  import { Check } from 'lucide-svelte';

  const groups: { base: Base; name: string }[] = [
    { base: 'dark', name: 'Тёмные' },
    { base: 'light', name: 'Светлые' },
  ];
  const own = $derived(SKINS.find((s) => s.id === app.look[app.theme])?.like);
  const accents = $derived(ACCENTS.filter((a) => a.id !== own || a.id === app.look.accent));
  const auto = $derived(app.look.mode === 'auto');

  // Following the system needs one dark and one light theme, so both groups
  // keep their own choice; otherwise picking a theme also picks dark or light.
  const on = (id: string, base: Base) => app.look[base] === id && (auto || app.look.mode === base);
  const pick = (id: string, base: Base) => setLook({ [base]: id, mode: auto ? 'auto' : base });
</script>

<div class="picker">
  {#each groups as g (g.base)}
    <div class="group" role="group" aria-label={g.name}>
      <span class="label">{g.name}</span>
      <div class="skins">
        {#each SKINS.filter((s) => s.base === g.base) as s (s.id)}
          <button class="skin" class:on={on(s.id, g.base)} aria-pressed={on(s.id, g.base)} onclick={() => pick(s.id, g.base)}>
            <span class="sample" data-theme={g.base} data-skin={s.id} data-accent={app.look.accent} aria-hidden="true">
              <span class="side"><i class="dot"></i><i></i><i></i></span>
              <span class="page"><i class="head"></i><i></i><i class="cta"></i></span>
            </span>
            <span class="name">{s.name}{#if on(s.id, g.base)}<Check size={13} strokeWidth={2.6} />{/if}</span>
          </button>
        {/each}
      </div>
    </div>
  {/each}

  <label class="auto">
    <input type="checkbox" checked={auto} onchange={(e) => setLook({ mode: e.currentTarget.checked ? 'auto' : app.theme })} />
    <span>Менять вместе с системой<small>{auto ? 'Отметьте по одной тёмной и светлой теме: Bastion Terminal переключит их сам.' : 'Светлая тема днём и тёмная вечером, если так настроен компьютер.'}</small></span>
  </label>

  <div class="group" role="group" aria-label="Цвет кнопок и выделения">
    <span class="label">Цвет кнопок и выделения</span>
    <div class="accents">
      {#each accents as a (a.id)}
        <button
          class="accent-dot"
          class:on={app.look.accent === a.id}
          aria-pressed={app.look.accent === a.id}
          aria-label={a.name}
          title={a.name}
          data-theme={app.theme}
          data-skin={app.look[app.theme]}
          data-accent={a.id}
          onclick={() => setLook({ accent: a.id })}
        >{#if app.look.accent === a.id}<Check size={14} strokeWidth={3} />{/if}</button>
      {/each}
      <span class="muted">{ACCENTS.find((a) => a.id === app.look.accent)?.name}</span>
    </div>
  </div>
</div>

<style>
  .picker {
    display: grid;
    gap: 16px;
  }
  .group {
    display: grid;
    gap: 7px;
  }
  .label {
    font-size: 12.5px;
    color: var(--text-3);
  }
  .skins {
    display: grid;
    grid-template-columns: repeat(4, minmax(0, 1fr));
    gap: 10px;
  }
  .skin {
    padding: 0;
    text-align: left;
    display: grid;
    gap: 5px;
  }
  .sample {
    display: grid;
    grid-template-columns: 30% 1fr;
    height: 62px;
    border-radius: 8px;
    overflow: hidden;
    background: var(--bg);
    border: 1px solid var(--border-strong);
  }
  .skin.on .sample {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }
  .skin:hover .sample {
    border-color: var(--text-3);
  }
  .side {
    background: var(--bg-1);
    border-right: 1px solid var(--border);
    padding: 8px 6px;
    display: grid;
    gap: 5px;
    align-content: start;
  }
  .page {
    padding: 9px 9px;
    display: grid;
    gap: 6px;
    align-content: start;
    justify-items: start;
  }
  i {
    display: block;
    height: 4px;
    width: 100%;
    border-radius: 2px;
    background: var(--text-4);
  }
  i.dot {
    width: 8px;
    height: 8px;
    background: var(--accent);
  }
  i.head {
    width: 62%;
    height: 6px;
    background: var(--text);
  }
  i.cta {
    width: 46%;
    height: 12px;
    margin-top: 3px;
    border-radius: 4px;
    background: var(--accent);
  }
  .name {
    display: flex;
    align-items: center;
    gap: 5px;
    font-size: 12.5px;
    color: var(--text-2);
  }
  .skin.on .name {
    color: var(--text);
    font-weight: 600;
  }
  .name > :global(svg) {
    color: var(--accent);
    flex: none;
  }
  .auto {
    display: flex;
    gap: 9px;
    align-items: flex-start;
    cursor: pointer;
  }
  .auto input {
    margin: 3px 0 0;
    accent-color: var(--accent);
  }
  .auto small {
    display: block;
    font-size: 12px;
    color: var(--text-3);
  }
  .accents {
    display: flex;
    align-items: center;
    gap: 10px;
  }
  .accent-dot {
    width: 26px;
    height: 26px;
    padding: 0;
    border-radius: 50%;
    display: grid;
    place-items: center;
    background: var(--accent);
    color: var(--accent-ink);
  }
  .accent-dot.on {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }
  @media (max-height: 700px) {
    .picker {
      gap: 12px;
    }
    .sample {
      height: 54px;
    }
  }
  .skin:focus-visible,
  .accent-dot:focus-visible {
    outline: 2px solid var(--text);
    outline-offset: 4px;
    border-radius: 8px;
  }
  .accent-dot:focus-visible {
    border-radius: 50%;
  }
</style>
