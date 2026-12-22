<script lang="ts">
  // A new password: typed or made up, copied, and confirmed as saved elsewhere.
  import { api } from '../../../lib/events';
  import { toast, errText } from '../../../lib/state.svelte';
  import { Wand2, Copy, Eye, EyeOff } from 'lucide-svelte';
  let {
    value = $bindable(''),
    saved = $bindable(false),
    label,
    lost,
  }: { value: string; saved: boolean; label: string; lost: string } = $props();
  const fid = `np-${Math.random().toString(36).slice(2)}`;
  let show = $state(false);
  const short = $derived(value.length > 0 && [...value].length < 12);

  async function make() {
    try {
      value = await api.EncryptSuggest();
      show = true;
      saved = false;
    } catch (e) {
      toast('error', errText(e));
    }
  }
  async function copy() {
    try {
      await navigator.clipboard.writeText(value);
      toast('ok', 'Пароль скопирован. Вставьте его в менеджер паролей.');
    } catch {
      show = true;
      toast('warn', 'Скопировать не вышло: выделите пароль и скопируйте вручную.');
    }
  }
</script>

<div class="np">
  <label class="lbl" for={fid}>{label}</label>
  <div class="line">
    <input id={fid} class="mono" type={show ? 'text' : 'password'} bind:value autocomplete="off" spellcheck="false" placeholder="не короче 12 символов" />
    <button class="btn icon" type="button" onclick={() => (show = !show)} title={show ? 'Скрыть' : 'Показать'}>{#if show}<EyeOff size={14} />{:else}<Eye size={14} />{/if}</button>
    <button class="btn" type="button" onclick={make}><Wand2 size={14} /> Придумать</button>
    <button class="btn" type="button" onclick={copy} disabled={!value}><Copy size={14} /> Копировать</button>
  </div>
  {#if short}<p class="warn small">Слишком короткий: нужно хотя бы 12 символов.</p>{/if}
  <label class="chk"><input type="checkbox" bind:checked={saved} disabled={!value || short} /> <span>{lost}</span></label>
</div>

<style>
  .np {
    display: grid;
    gap: 7px;
  }
  .lbl {
    font-size: 12.5px;
    color: var(--text-3);
  }
  .line {
    display: flex;
    gap: 6px;
    flex-wrap: wrap;
  }
  .line input {
    flex: 1 1 260px;
    min-width: 0;
    max-width: 380px;
  }
  .chk {
    display: flex;
    gap: 8px;
    align-items: flex-start;
    font-size: 13px;
    line-height: 1.45;
    max-width: 75ch;
  }
  .chk input {
    margin-top: 3px;
    flex: none;
  }
  .small {
    font-size: 12px;
  }
</style>
