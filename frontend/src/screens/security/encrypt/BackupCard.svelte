<script lang="ts">
  import type { desktop } from '../../../../wailsjs/go/models';
  import { toast, errText, openFiles } from '../../../lib/state.svelte';
  import { api } from '../../../lib/events';
  import { when } from '../../../lib/format';
  import Explain from '../../../components/Explain.svelte';
  import Modal from '../../../components/Modal.svelte';
  import JobView from './JobView.svelte';
  import NewPassword from './NewPassword.svelte';
  import { CloudUpload, Settings2, List, Download, Copy, AlertTriangle, FolderOpen, Info } from 'lucide-svelte';

  let { server, v, reload }: { server: desktop.ServerView; v: desktop.CryptInfo; reload: () => Promise<unknown> } = $props();
  let ask = $state<'' | 'setup' | 'list' | 'off'>('');
  let busy = $state('');
  let err = $state('');
  let b = $state(blank());
  let saved = $state(false);
  let pub = $state('');
  let copies = $state<desktop.CryptCopy[] | null>(null);

  function blank() {
    return { kind: 's3', password: '', time: '03:30', endpoint: '', bucket: '', key_id: '', secret: '', region: '', host: '', port: 22, user: '', path: 'bastion-copies' };
  }
  const running = $derived(v.backup_job.state === 'running');
  const failed = $derived(v.backup_job.state === 'fail' || v.backup_job.state === 'broken');
  const okAt = $derived(v.backup_ok ? new Date(v.backup_ok * 1000).toISOString() : '');
  const stale = $derived(v.backup && !running && (!v.backup_ok || Date.now() / 1000 - v.backup_ok > 3 * 86400));
  const filled = $derived(b.kind === 's3' ? b.endpoint && b.bucket && b.key_id && b.secret : b.host && b.user && b.path && b.port);
  const fetched = $derived(v.backup_job.kind === 'fetch' && v.backup_job.state === 'ok');

  async function run(what: string, fn: () => Promise<unknown>, done = '', keep = false) {
    busy = what;
    err = '';
    try {
      await fn();
      if (!keep) ask = '';
      if (done) toast('ok', done, 8000);
      if (!keep) await reload();
    } catch (e) {
      err = errText(e);
      if (!ask) toast('error', err, 10000);
    } finally {
      busy = '';
    }
  }
  function setup() {
    b = blank();
    saved = false;
    err = pub = '';
    ask = 'setup';
  }
  function list() {
    copies = null;
    ask = 'list';
    void run('list', async () => (copies = (await api.EncryptBackupList(server.ID)) ?? []), '', true);
  }
  async function copyKey() {
    try {
      await navigator.clipboard.writeText(pub);
      toast('ok', 'Ключ скопирован.');
    } catch {
      toast('warn', 'Скопировать не вышло: выделите ключ и скопируйте вручную.');
    }
  }
</script>

<div class="card">
  <div class="en-top">
    <span class="en-ico" class:on={v.backup && !stale && !failed}><CloudUpload size={18} /></span>
    <div class="grow">
      <h3>Зашифрованные копии у другой компании</h3>
      <p class="muted en-small">
        {#if v.backup}Каждый день в {v.backup_time} (время сервера) → <span class="mono">{v.backup_where}</span>{:else}Не настроены{/if}
      </p>
    </div>
  </div>
  {#if !v.backup}
    <Explain
      compact
      items={[
        { tone: 'what', label: 'Что это', text: 'Раз в день Bastion Terminal снимает слепки баз данных, шифрует их вместе с файлами сайтов и настройками Coolify прямо на сервере и только потом отправляет. Тот, у кого лежат копии, прочитать их не может.' },
        { tone: 'why', label: 'Зачем у другой компании', text: 'Если хостер заблокирует аккаунт, потеряет диск или закроется, копии у него же пропадут вместе с сервером.' },
        { tone: 'how', label: 'Где хранить', text: 'Подойдёт любое хранилище с доступом по S3 (Backblaze B2, Cloudflare R2, Wasabi, Yandex Object Storage и другие) или второй ваш сервер у другого хостера.' },
        { tone: 'risk', label: 'Важно', text: 'Пароли от копий лежат внутри зашифрованного хранилища. Пока оно закрыто, копии не делаются.' },
      ]}
    />
  {/if}
  {#if v.state !== 'open'}
    <p class="en-warnline calm"><Info size={14} /> <span>{v.state === 'none' ? 'Сначала создайте зашифрованное хранилище выше: в нём будут лежать пароли от копий.' : 'Откройте хранилище, чтобы копии снова делались.'}</span></p>
  {:else}
    {#if v.backup}
      {#if stale}<p class="en-warnline"><AlertTriangle size={14} /> <span>{v.backup_ok ? `Последняя удачная копия была ${when(okAt)}.` : 'Ни одной удачной копии пока нет.'}</span></p>
      {:else if okAt}<p class="en-small" style="margin-top:10px">Последняя удачная копия: <b>{when(okAt)}</b></p>{/if}
    {/if}
    {#if running || failed || fetched}
      <div class="en-box">
        <b>{v.backup_job.kind === 'fetch' ? 'Восстановление из копии' : 'Создание копии'}</b>
        <JobView job={v.backup_job} />
        {#if fetched}<div class="row en-act"><button class="btn sm" onclick={() => openFiles('/srv/bastion-vault/restored')}><FolderOpen size={13} /> Открыть восстановленные файлы</button></div>{/if}
      </div>
    {/if}
    <div class="row en-act">
      {#if v.backup}
        <button class="btn sm primary" disabled={running || !!busy} onclick={() => run('now', () => api.EncryptBackupNow(server.ID))}><CloudUpload size={13} /> Сделать копию сейчас</button>
        <button class="btn sm" disabled={!!busy} onclick={list}><List size={13} /> Список копий</button>
        <button class="btn sm" disabled={running || !!busy} onclick={setup}><Settings2 size={13} /> Изменить</button>
        <button class="btn ghost sm" disabled={running || !!busy} onclick={() => { err = ''; ask = 'off'; }}>Выключить</button>
      {:else}
        <button class="btn primary" onclick={setup}><Settings2 size={15} /> Настроить копии…</button>
      {/if}
    </div>
  {/if}
</div>

{#if ask === 'setup'}
  <Modal title="Куда отправлять копии" width={680} onclose={busy ? undefined : () => (ask = '')}>
    <div class="en-form">
      <div class="row">
        <button class="btn sm" class:primary={b.kind === 's3'} onclick={() => (b.kind = 's3')}>Облачное хранилище (S3)</button>
        <button class="btn sm" class:primary={b.kind === 'sftp'} onclick={() => (b.kind = 'sftp')}>Другой мой сервер (SSH)</button>
      </div>
      {#if b.kind === 's3'}
        <p class="muted en-small">Создайте бакет и ключ доступа к нему в личном кабинете хранилища. Дайте ключу права только на этот бакет.</p>
        <div class="en-grid">
          <label>Адрес (endpoint)<input class="mono" bind:value={b.endpoint} placeholder="https://s3.example.com" spellcheck="false" /></label>
          <label>Бакет<input class="mono" bind:value={b.bucket} placeholder="my-copies" spellcheck="false" /></label>
          <label>Ключ доступа<input class="mono" bind:value={b.key_id} autocomplete="off" spellcheck="false" /></label>
          <label>Секретный ключ<input class="mono" type="password" bind:value={b.secret} autocomplete="off" /></label>
          <label>Регион, если требуется<input class="mono" bind:value={b.region} placeholder="можно оставить пустым" spellcheck="false" /></label>
        </div>
      {:else}
        <div class="en-grid">
          <label>Адрес сервера<input class="mono" bind:value={b.host} placeholder="203.0.113.10" spellcheck="false" /></label>
          <label>Порт SSH<input type="number" min="1" max="65535" bind:value={b.port} /></label>
          <label>Пользователь<input class="mono" bind:value={b.user} placeholder="backup" spellcheck="false" /></label>
          <label>Папка для копий<input class="mono" bind:value={b.path} spellcheck="false" /></label>
        </div>
        {#if pub}
          <p class="en-small">Добавьте этот ключ пользователю <span class="mono">{b.user || '…'}</span> на том сервере, в файл <span class="mono">~/.ssh/authorized_keys</span>:</p>
          <pre class="selectable en-key">{pub}</pre>
          <div><button class="btn sm" onclick={copyKey}><Copy size={13} /> Копировать ключ</button></div>
        {:else}
          <div><button class="btn sm" disabled={!!busy} onclick={() => run('key', async () => (pub = await api.EncryptBackupKey(server.ID)), '', true)}>{busy === 'key' ? 'Создаю ключ…' : 'Показать ключ для того сервера'}</button></div>
        {/if}
      {/if}
      <label class="en-time">Время каждый день, по часам сервера <input type="time" bind:value={b.time} /></label>
      <NewPassword bind:value={b.password} bind:saved label="Пароль для копий" lost="Я сохранил этот пароль отдельно от сервера. Без него копии не открыть, даже если сервер пропадёт." />
      {#if err}<p class="bad en-small selectable">{err}</p>{/if}
    </div>
    {#snippet footer()}
      <button class="btn" disabled={!!busy} onclick={() => (ask = '')}>Отмена</button>
      <button class="btn primary" disabled={!!busy || !filled || !saved || [...b.password].length < 12} onclick={() => run('set', () => api.EncryptBackupSet(server.ID, b), 'Копии настроены, делаю первую.')}>{busy === 'set' ? 'Проверяю место для копий…' : 'Проверить и включить'}</button>
    {/snippet}
  </Modal>
{:else if ask === 'list'}
  <Modal title="Копии" width={620} onclose={() => (ask = '')}>
    {#if err}<p class="bad selectable">{err}</p>
    {:else if !copies}<p class="pulse muted">Спрашиваю у хранилища копий…</p>
    {:else if !copies.length}<p class="muted">Копий пока нет.</p>
    {:else}
      <p class="muted en-small" style="margin-bottom:10px">Копия скачается в отдельную папку внутри хранилища. Работающие сайты Bastion Terminal не трогает: нужное вы перенесёте сами.</p>
      <div class="en-copies">
        {#each copies as c (c.id)}
          <div class="row"><span class="grow">{when(c.time)} <span class="dim mono">{c.id.slice(0, 8)}</span></span><button class="btn sm" disabled={running || !!busy} onclick={() => run('fetch', () => api.EncryptBackupFetch(server.ID, c.id), 'Скачиваю копию.')}><Download size={13} /> Скачать на сервер</button></div>
        {/each}
      </div>
    {/if}
    {#snippet footer()}<button class="btn" onclick={() => (ask = '')}>Закрыть</button>{/snippet}
  </Modal>
{:else if ask === 'off'}
  <Modal title="Выключить копии?" onclose={() => (ask = '')}>
    <p>Новых копий больше не будет. Уже отправленные останутся на месте и откроются вашим паролем. Ключи доступа с сервера удалятся.</p>
    {#if err}<p class="bad en-small selectable">{err}</p>{/if}
    {#snippet footer()}<button class="btn" onclick={() => (ask = '')}>Отмена</button><button class="btn danger" disabled={!!busy} onclick={() => run('off', () => api.EncryptBackupOff(server.ID), 'Копии выключены.')}>Выключить</button>{/snippet}
  </Modal>
{/if}
