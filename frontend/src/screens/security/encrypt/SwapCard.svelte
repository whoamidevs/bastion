<script lang="ts">
  import type { desktop } from '../../../../wailsjs/go/models';
  import { toast, errText } from '../../../lib/state.svelte';
  import { api } from '../../../lib/events';
  import { bytes } from '../../../lib/format';
  import Explain from '../../../components/Explain.svelte';
  import { MemoryStick, ShieldCheck, AlertTriangle, Undo2 } from 'lucide-svelte';

  let { server, v, reload }: { server: desktop.ServerView; v: desktop.CryptInfo; reload: () => Promise<unknown> } = $props();
  let busy = $state('');
  let err = $state('');
  const open = $derived(v.swap.filter((s) => !s.encrypted));
  const total = $derived(open.reduce((s, x) => s + x.size_kb, 0));
  const smallMem = $derived(v.mem_kb < 4 * 1048576);

  async function set(mode: string, done: string) {
    busy = mode;
    err = '';
    try {
      await api.EncryptSwap(server.ID, mode);
      toast('ok', done);
      await reload();
    } catch (e) {
      err = errText(e);
    } finally {
      busy = '';
    }
  }
</script>

<div class="card">
  <div class="en-top">
    <span class="en-ico" class:on={!open.length}><MemoryStick size={18} /></span>
    <div class="grow">
      <h3>Файл подкачки</h3>
      <p class="muted en-small">
        {#if open.length}Лежит на диске открыто: {open.map((s) => s.path).join(', ')} · {bytes(total * 1024)}
        {:else if v.swap_mode === 'encrypt'}Зашифрован. Ключ каждый раз новый и на диск не попадает
        {:else if v.swap.length}Зашифрован
        {:else}Подкачки нет, на диск из памяти ничего не пишется{/if}
      </p>
    </div>
    {#if !open.length}<span class="pill mint"><ShieldCheck size={12} /> в порядке</span>{/if}
  </div>
  {#if open.length}
    <Explain
      compact
      items={[
        { tone: 'why', label: 'Зачем', text: 'Когда памяти не хватает, система пишет её куски на диск. Туда попадают пароли, ключи и содержимое сайтов, и там они остаются, даже если всё остальное зашифровано.' },
        { tone: 'changes', label: 'Что сделает Bastion Terminal', text: 'Зашифрует подкачку случайным ключом, который создаётся при каждом включении сервера и нигде не хранится, а старое содержимое затрёт. Вводить ничего не придётся.' },
        { tone: 'risk', label: 'Если отключить совсем', text: smallMem ? 'На этом сервере мало памяти: без подкачки программы могут закрываться, когда она кончится. Лучше зашифровать.' : 'Когда память кончится, система начнёт закрывать программы. Зашифровать надёжнее.' },
      ]}
    />
    {#if v.swap_mode}
      <p class="en-warnline"><AlertTriangle size={14} /> <span>После того как Bastion Terminal защитил подкачку, на сервере появилась ещё одна, открытая. Верните всё как было и защитите заново.</span></p>
    {:else}
      <div class="row en-act">
        <button class="btn primary" disabled={!!busy || !!v.problem} onclick={() => set('encrypt', 'Подкачка зашифрована.')}>{busy === 'encrypt' ? 'Шифрую…' : 'Зашифровать'}</button>
        <button class="btn" disabled={!!busy || !!v.problem} onclick={() => set('off', 'Подкачка отключена, старое содержимое затёрто.')}>{busy === 'off' ? 'Отключаю…' : 'Отключить совсем'}</button>
      </div>
      {#if v.problem}<p class="warn en-small" style="margin-top:8px">{v.problem}</p>{/if}
    {/if}
  {/if}
  {#if v.swap_mode}
    <div class="row en-act"><button class="btn sm" disabled={!!busy} onclick={() => set('restore', 'Подкачка возвращена как была.')}><Undo2 size={13} /> {busy === 'restore' ? 'Возвращаю…' : 'Вернуть как было'}</button></div>
  {/if}
  {#if err}<p class="bad en-small selectable" style="margin-top:8px">{err}</p>{/if}
</div>
