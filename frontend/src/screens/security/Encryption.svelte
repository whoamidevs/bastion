<script lang="ts">
  import type { desktop } from '../../../wailsjs/go/models';
  import { api } from '../../lib/events';
  import { createLoader } from '../../lib/load.svelte';
  import Waiting from '../../components/Waiting.svelte';
  import SecHead from '../../components/SecHead.svelte';
  import Storage from './encrypt/Storage.svelte';
  import SwapCard from './encrypt/SwapCard.svelte';
  import BackupCard from './encrypt/BackupCard.svelte';
  import PersonalCard from './encrypt/PersonalCard.svelte';

  let { server }: { server: desktop.ServerView } = $props();
  const L = createLoader(() => api.EncryptInfo(server.ID));
  const v = $derived(L.st.data);
  const online = $derived(server.state === 'online');
  const working = $derived(v?.job.state === 'running' || v?.backup_job.state === 'running');

  let asked = '';
  $effect(() => {
    if (online && asked !== server.ID) {
      asked = server.ID;
      void L.load();
    }
    if (!online) asked = '';
  });

  // Work on the server goes on by itself; the screen only looks at it.
  $effect(() => {
    if (!online || !working) return;
    let stop = false;
    let timer: ReturnType<typeof setTimeout>;
    const look = async () => {
      try {
        const j = await api.EncryptJobs(server.ID);
        if (stop || !L.st.data) return;
        L.st.data.used_kb = j.used_kb;
        if (j.job.state !== 'running' && j.backup_job.state !== 'running') {
          await L.load();
          return;
        }
        L.st.data.job = j.job;
        L.st.data.backup_job = j.backup_job;
      } catch {
        /* the connection may blink; the next look will tell */
      }
      if (!stop) timer = setTimeout(look, 3000);
    };
    timer = setTimeout(look, 1500);
    return () => {
      stop = true;
      clearTimeout(timer);
    };
  });
</script>

{#if !online}
  <Waiting {server} text="Шифрование настраивается на подключённом сервере." />
{:else}
  <div class="fade-in">
    <SecHead
      title="Шифрование"
      sub="Чтобы тот, у кого окажется копия диска вашего сервера, увидел в ней только случайный набор символов."
      busy={L.st.busy}
      onrefresh={v ? L.load : undefined}
    />
    {#if L.st.error}<p class="bad selectable">{L.st.error}</p>{/if}
    {#if !v}
      {#if L.st.busy}<div class="empty"><div class="pulse muted">Смотрю, что лежит на сервере и сколько занимает…</div></div>{/if}
    {:else}
      <div class="stack">
        <Storage {server} {v} reload={L.load} />
        <SwapCard {server} {v} reload={L.load} />
        <BackupCard {server} {v} reload={L.load} />
        <PersonalCard {server} />
      </div>
    {/if}
  </div>
{/if}

<style>
  .stack {
    display: grid;
    gap: 12px;
    grid-template-columns: minmax(0, 1fr);
  }
  .stack > :global(.card) {
    margin: 0;
  }
</style>
