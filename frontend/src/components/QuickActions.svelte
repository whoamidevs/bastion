<script lang="ts">
  import type { desktop } from '../../wailsjs/go/models';
  import { app, live, toast, errText, openPlaybook, openSecurity } from '../lib/state.svelte';
  import { api } from '../lib/events';
  import Modal from './Modal.svelte';
  import { Power, PackageCheck, ShieldCheck, FileDown, RotateCw, Rocket, ScanSearch } from 'lucide-svelte';

  let { server }: { server: desktop.ServerView } = $props();
  const snap = $derived(live.snapshots[server.ID]);
  let info = $state<desktop.RebootInfo | null>(null);
  let confirm = $state(false);
  let rebooting = $state(false);
  let pdfBusy = $state(false);

  $effect(() => {
    if (app.ask === 'reboot') {
      app.ask = '';
      confirm = true;
    }
  });
  // Fetch the packages behind "reboot required" once it appears.
  $effect(() => {
    if (snap?.RebootRequired && server.state === 'online' && !info) {
      void api.RebootInfo(server.ID).then((r) => (info = r)).catch(() => {});
    }
  });

  // With an encrypted storage the sites wait for its password after a reboot.
  let encrypted = $state(false);
  $effect(() => {
    if (confirm && server.state === 'online') void api.EncryptInUse(server.ID).then((x) => (encrypted = x)).catch(() => {});
  });

  async function reboot() {
    rebooting = true;
    try {
      await api.RebootServer(server.ID);
      confirm = false;
      toast('info', 'Перезагрузка началась. Bastion Terminal подключится сам, когда сервер загрузится.', 8000);
    } catch (e) {
      toast('error', errText(e), 9000);
    } finally {
      rebooting = false;
    }
  }
  async function pdf() {
    pdfBusy = true;
    try {
      const p = await api.SavePDFReport(server.ID);
      toast('ok', `PDF-отчёт сохранён: ${p}`, 8000);
    } catch (e) {
      toast('error', errText(e));
      openSecurity('checks');
    } finally {
      pdfBusy = false;
    }
  }
  const pkgs = $derived(info?.packages ?? []);
</script>

<div class="card qa">
  <h3>Быстрые действия</h3>
  {#if snap?.RebootRequired}
    <div class="need">
      <RotateCw size={14} />
      <div>
        <b>Нужна перезагрузка</b> — обновления вступят в силу только после неё.
        {#if pkgs.length}<div class="muted small">Обновились: <span class="mono">{pkgs.slice(0, 6).join(', ')}{pkgs.length > 6 ? ` и ещё ${pkgs.length - 6}` : ''}</span></div>{/if}
        {#if info?.newest_kernel}<div class="muted small">Сейчас работает ядро <span class="mono">{info.kernel}</span>, установлено <span class="mono">{info.newest_kernel}</span></div>{/if}
      </div>
    </div>
  {/if}
  <div class="btns">
    <button class="btn sm" class:primary={snap?.RebootRequired} onclick={() => (confirm = true)}><Power size={14} /> Перезагрузить</button>
    <button class="btn sm" onclick={() => openPlaybook('updates', { all: 'yes' })} title="Установить обновления пакетов: сначала покажет, что обновится"><PackageCheck size={14} /> Обновить пакеты{#if snap?.Updates?.Total} · {snap.Updates.Total}{/if}</button>
    <button class="btn sm" onclick={() => (app.baseline = server.ID)} disabled={server.state !== 'online'} title="Ключ, пароли выключены, фаервол, fail2ban и автообновления — по очереди, с проверкой входа"><Rocket size={14} /> Новый сервер за 5 минут</button>
    <button class="btn sm" onclick={() => openSecurity('checks')}><ShieldCheck size={14} /> Проверить безопасность</button>
    <button class="btn sm" onclick={() => openSecurity('compromise')} title="Поиск следов взлома: чужие программы, майнеры, лишние ключи"><ScanSearch size={14} /> Признаки взлома</button>
    <button class="btn sm" onclick={pdf} disabled={pdfBusy || !server.score} title={server.score ? 'Отчёт для заказчика или руководителя' : 'Сначала проверьте безопасность'}><FileDown size={14} /> PDF-отчёт</button>
  </div>
</div>

{#if confirm}
  <Modal title="Перезагрузить {server.Name}?" danger onclose={() => (confirm = false)}>
    <p>Сервер выключится и загрузится заново: сайты и службы будут недоступны примерно минуту, все подключения (терминал, файлы) оборвутся.</p>
    <p class="muted" style="margin-top:8px">Bastion Terminal подождёт, пока сервер загрузится, и подключится сам{server.auth_method === 'keyboard-interactive' || server.auth_method === 'password' ? ' — понадобится ввести код или пароль' : ''}.</p>
    {#if encrypted}<p class="warn" style="margin-top:8px">На сервере есть зашифрованное хранилище. После перезагрузки сайты не поднимутся, пока вы не введёте его пароль: Безопасность → Шифрование.</p>{/if}
    {#snippet footer()}
      <button class="btn" onclick={() => (confirm = false)}>Отмена</button>
      <button class="btn danger" onclick={reboot} disabled={rebooting}><Power size={14} /> Перезагрузить</button>
    {/snippet}
  </Modal>
{/if}

<style>
  .btns {
    display: flex;
    gap: 6px;
    flex-wrap: wrap;
  }
  .need {
    display: flex;
    gap: 10px;
    align-items: flex-start;
    padding: 8px 10px;
    margin-bottom: 10px;
    border-radius: var(--radius-s);
    background: var(--amber-bg);
    color: var(--text);
    font-size: 12.5px;
  }
  .need :global(svg) {
    color: var(--amber);
    flex: none;
    margin-top: 2px;
  }
  .small {
    font-size: 12px;
  }
</style>
