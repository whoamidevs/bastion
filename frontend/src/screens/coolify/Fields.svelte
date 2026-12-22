<script lang="ts" module>
  export type Field = {
    key: string;
    label: string;
    type?: 'text' | 'number' | 'bool' | 'area' | 'select' | 'secret' | 'freq';
    options?: [string, string][];
    hint?: string;
    placeholder?: string;
    rows?: number;
    wide?: boolean;
    required?: boolean;
  };
  // fold: shown closed, for settings few people need.
  export type Group = { title?: string; fields: Field[]; fold?: boolean };

  /** How often, in the words Coolify itself accepts; anything else is cron. */
  export const freqs: [string, string][] = [['hourly', 'каждый час'], ['daily', 'каждый день'], ['weekly', 'каждую неделю'], ['monthly', 'каждый месяц'], ['yearly', 'каждый год']];
  export const freqLabel = (f?: string | null) => freqs.find(([v]) => v === f)?.[1] ?? f ?? '';

  /** Values in the shape the inputs can hold: '' for no text, false for no flag. */
  export function initial(groups: Group[], from: (key: string) => unknown): Record<string, any> {
    const out: Record<string, any> = {};
    for (const g of groups) {
      for (const f of g.fields) {
        const v = from(f.key);
        if (f.type === 'bool') out[f.key] = v === true || v === 1 || v === '1' || v === 'true';
        else if (f.type === 'number') out[f.key] = v === undefined || v === null || v === '' ? null : Number(v);
        else out[f.key] = v === undefined || v === null ? '' : String(v);
      }
    }
    return out;
  }

  /** Only what differs from the starting values. */
  export function changes(groups: Group[], was: Record<string, any>, now: Record<string, any>): Record<string, any> {
    const out: Record<string, any> = {};
    for (const g of groups) {
      for (const f of g.fields) {
        let v = now[f.key];
        if (f.type === 'number') v = v === '' || v === undefined || v === null || Number.isNaN(Number(v)) ? null : Number(v);
        if (v !== was[f.key]) out[f.key] = v;
      }
    }
    return out;
  }
</script>

<script lang="ts">
  import { Eye, EyeOff } from 'lucide-svelte';

  let { groups, values = $bindable(), disabled = false }: { groups: Group[]; values: Record<string, any>; disabled?: boolean } = $props();
  let shown = $state<Record<string, boolean>>({});
</script>

{#each groups as g}
  {#if g.fold}
    <details class="fold"><summary>{g.title}</summary>{@render grid(g)}</details>
  {:else}
    {#if g.title}<h4>{g.title}</h4>{/if}
    {@render grid(g)}
  {/if}
{/each}

{#snippet grid(g: Group)}
  <div class="fgrid">
    {#each g.fields as f (f.key)}
      {#if f.type === 'bool'}
        <label class="fbool" class:wide={f.wide}>
          <input type="checkbox" bind:checked={values[f.key]} {disabled} />
          <span><span class="lbl">{f.label}</span>{#if f.hint}<small class="muted">{f.hint}</small>{/if}</span>
        </label>
      {:else}
        <label class="ffield" class:wide={f.wide || f.type === 'area'}>
          <span class="lbl">{f.label}{#if f.required}<i class="req"> *</i>{/if}</span>
          {#if f.type === 'area'}
            <textarea class="mono" rows={f.rows ?? 3} placeholder={f.placeholder} spellcheck="false" bind:value={values[f.key]} {disabled}></textarea>
          {:else if f.type === 'select'}
            <select bind:value={values[f.key]} {disabled}>
              {#each f.options ?? [] as [v, l]}<option value={v}>{l}</option>{/each}
            </select>
          {:else if f.type === 'freq'}
            <span class="freq">
              <select value={freqs.some(([v]) => v === values[f.key]) ? values[f.key] : ''} onchange={(e) => (values[f.key] = e.currentTarget.value || '0 3 * * *')} {disabled}>
                {#each freqs as [v, l]}<option value={v}>{l}</option>{/each}
                <option value="">своё расписание (cron)</option>
              </select>
              {#if !freqs.some(([v]) => v === values[f.key])}<input class="mono" type="text" aria-label="Расписание cron" placeholder="0 3 * * *" bind:value={values[f.key]} {disabled} />{/if}
            </span>
          {:else if f.type === 'number'}
            <input class="mono" type="number" placeholder={f.placeholder} bind:value={values[f.key]} {disabled} />
          {:else if f.type === 'secret'}
            <span class="secret">
              <input class="mono" type={shown[f.key] ? 'text' : 'password'} autocomplete="off" placeholder={f.placeholder} bind:value={values[f.key]} {disabled} />
              <button type="button" class="btn sm ghost icon" title={shown[f.key] ? 'Скрыть' : 'Показать'} onclick={() => (shown[f.key] = !shown[f.key])}>
                {#if shown[f.key]}<EyeOff size={13} />{:else}<Eye size={13} />{/if}
              </button>
            </span>
          {:else}
            <input class="mono" type="text" placeholder={f.placeholder} spellcheck="false" autocomplete="off" bind:value={values[f.key]} {disabled} />
          {/if}
          {#if f.hint}<small class="muted">{f.hint}</small>{/if}
        </label>
      {/if}
    {/each}
  </div>
{/snippet}

<style>
  .fold {
    margin-top: 16px;
  }
  .fold summary {
    margin-bottom: 8px;
    font-size: 11.5px;
    font-weight: 600;
    color: var(--text-3);
    text-transform: uppercase;
    letter-spacing: 0.06em;
    cursor: pointer;
  }
  .fold summary:hover {
    color: var(--text);
  }
  h4 {
    margin: 18px 0 8px;
    font-size: 11.5px;
    font-weight: 600;
    color: var(--text-3);
    text-transform: uppercase;
    letter-spacing: 0.06em;
  }
  h4:first-child {
    margin-top: 0;
  }
  .fgrid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(240px, 1fr));
    gap: 10px 14px;
  }
  .ffield {
    display: flex;
    flex-direction: column;
    gap: 4px;
    min-width: 0;
  }
  .wide {
    grid-column: 1 / -1;
  }
  .lbl {
    font-size: 12.5px;
    font-weight: 500;
  }
  .req {
    color: var(--rose);
    font-style: normal;
  }
  small {
    display: block;
    font-size: 11.5px;
    line-height: 1.4;
  }
  input[type='text'],
  input[type='password'],
  input[type='number'],
  select,
  textarea {
    width: 100%;
    min-width: 0;
    font-size: 12.5px;
  }
  textarea {
    resize: vertical;
    line-height: 1.45;
  }
  .freq,
  .secret {
    display: flex;
    gap: 4px;
  }
  .fbool {
    display: flex;
    align-items: flex-start;
    gap: 8px;
    cursor: pointer;
    padding-top: 4px;
  }
  .fbool input {
    margin-top: 2px;
  }
</style>
