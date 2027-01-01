<script lang="ts">
  import type { desktop } from '../../../../wailsjs/go/models';
  import { openFiles } from '../../../lib/state.svelte';
  import { api } from '../../../lib/events';
  import { createLoader } from '../../../lib/load.svelte';
  import { FileWarning, Search, FolderOpen, ShieldCheck } from 'lucide-svelte';

  let { server }: { server: desktop.ServerView } = $props();
  const L = createLoader(() => api.EncryptPersonal(server.ID));
  const found = $derived(L.st.data);
  const folder = (p: string) => p.slice(0, p.lastIndexOf('/')) || '/';
</script>

<div class="card">
  <div class="en-top">
    <span class="en-ico" class:on={found?.length === 0}><FileWarning size={18} /></span>
    <div class="grow">
      <h3>Чему на сервере не место</h3>
      <p class="muted en-small">Кошельки, личные документы и главные пароли не кладите сюда вовсе, даже в зашифрованное хранилище: пока оно открыто, до него может добраться и хостер, и взломщик. Держите их на своём устройстве.</p>
    </div>
    <button class="btn sm" disabled={L.st.busy} onclick={L.load}><Search size={13} /> {L.st.busy ? 'Ищу…' : 'Найти такие файлы'}</button>
  </div>
  {#if L.st.error}<p class="bad en-small selectable">{L.st.error}</p>{/if}
  {#if found && !found.length}
    <p class="ok en-small en-res"><ShieldCheck size={13} /> По названиям ничего такого не нашлось. Содержимое файлов Bastion Terminal не читал.</p>
  {:else if found}
    <p class="muted en-small" style="margin-top:10px">Bastion Terminal судит по названиям и содержимое не читает, поэтому может ошибаться. Сам он ничего не удаляет.</p>
    {#each found as g (g.kind)}
      <div class="en-box">
        <b>{g.title}</b> <span class="muted">· {g.paths.length}</span>
        <p class="muted en-small">{g.why}</p>
        <ul class="en-files">
          {#each g.paths.slice(0, 12) as p}<li><span class="mono selectable">{p}</span> <button class="btn ghost sm" onclick={() => openFiles(folder(p))} title="Открыть папку" aria-label="Открыть папку"><FolderOpen size={12} /></button></li>{/each}
        </ul>
        {#if g.paths.length > 12}<p class="muted en-small">и ещё {g.paths.length - 12}</p>{/if}
      </div>
    {/each}
  {/if}
</div>
