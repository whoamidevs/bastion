<script lang="ts">
  import type { desktop } from '../../wailsjs/go/models';
  import { app, toast, errText, openServer } from '../lib/state.svelte';
  import { api } from '../lib/events';
  import { time } from '../lib/format';
  import Explain from '../components/Explain.svelte';
  import Modal from '../components/Modal.svelte';
  import SwitchKey from '../components/SwitchKey.svelte';
  import { KeyRound, Plus, RefreshCw, Copy, Lock, LockOpen, AlertTriangle, Server, Upload, RotateCw, ChevronDown, ChevronRight } from 'lucide-svelte';

  let view = $state<desktop.KeysView | null>(null);
  let scanning = $state(false);
  let showHelp = $state(false);
  let creating = $state(false);
  let installFor = $state<desktop.LocalKey | null>(null);
  let switchFor = $state<desktop.ServerView | null>(null);

  async function load() {
    try {
      view = await api.Keys();
    } catch (e) {
      toast('error', errText(e));
    }
  }
  async function scan() {
    scanning = true;
    try {
      view = await api.ScanKeys();
      const off = app.servers.filter((s) => s.state !== 'online').length;
      toast('ok', off ? `Проверены подключённые серверы. Неподключённые (${off}) показаны по прошлой проверке.` : 'Все серверы проверены');
    } catch (e) {
      toast('error', errText(e));
    } finally {
      scanning = false;
    }
  }
  $effect(() => {
    void load();
  });
  // Opened from a server ("Сменить ключ входа"): go straight to the switch dialog.
  $effect(() => {
    if (app.keysFor) {
      const s = app.servers.find((x) => x.ID === app.keysFor);
      app.keysFor = '';
      if (s) switchFor = s;
    }
  });

  const online = $derived(new Set(app.servers.filter((s) => s.state === 'online').map((s) => s.ID)));
  const anyScanned = $derived((view?.servers ?? []).some((s) => s.checked));

  function copy(text: string) {
    navigator.clipboard.writeText(text).then(
      () => toast('ok', 'Открытый ключ скопирован — его можно вставить в панель хостинга или в authorized_keys'),
      () => toast('error', 'Не удалось скопировать'),
    );
  }
  function shortFP(fp: string) {
    return fp.replace('SHA256:', '').slice(0, 12) + '…';
  }
  function age(t?: any): string {
    if (!t) return '';
    const days = Math.floor((Date.now() - new Date(t).getTime()) / 86400000);
    if (days < 1) return 'создан сегодня';
    if (days < 60) return `создан ${days} дн. назад`;
    const months = Math.floor(days / 30);
    if (months < 24) return `создан ${months} мес. назад`;
    return `создан ${Math.floor(months / 12)} г. назад`;
  }
  function serverOf(id: string) {
    return app.servers.find((s) => s.ID === id);
  }

  // --- new key ---
  let nkName = $state('');
  let nkComment = $state('');
  let nkPass = $state('');
  let nkPass2 = $state('');
  let nkBusy = $state(false);
  function openCreate() {
    const d = new Date();
    nkName = `bastion_${d.getFullYear()}${String(d.getMonth() + 1).padStart(2, '0')}${String(d.getDate()).padStart(2, '0')}`;
    nkComment = '';
    nkPass = nkPass2 = '';
    creating = true;
  }
  const nkError = $derived(
    !/^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/.test(nkName.trim())
      ? 'Латинские буквы, цифры, точка, дефис, подчёркивание'
      : nkPass !== nkPass2
        ? 'Пароли не совпадают'
        : '',
  );
  async function create() {
    nkBusy = true;
    try {
      const k = await api.GenerateKey(nkName.trim(), nkComment.trim(), nkPass);
      creating = false;
      toast('ok', `Ключ создан: ${k.path}`, 7000);
      await load();
    } catch (e) {
      toast('error', errText(e), 8000);
    } finally {
      nkBusy = false;
    }
  }

  // --- install on a server ---
  let insServer = $state('');
  let insUser = $state('');
  let insBusy = $state(false);
  function openInstall(k: desktop.LocalKey) {
    installFor = k;
    const first = app.servers.find((s) => s.state === 'online');
    insServer = first?.ID ?? '';
    insUser = first?.User ?? '';
  }
  async function install() {
    if (!installFor) return;
    insBusy = true;
    try {
      const file = await api.InstallKey(insServer, installFor.path ?? '', insUser.trim());
      toast('ok', `Ключ добавлен на сервер: ${file}. Старые ключи не тронуты.`, 7000);
      installFor = null;
      setTimeout(load, 1500);
    } catch (e) {
      toast('error', errText(e), 9000);
    } finally {
      insBusy = false;
    }
  }
</script>

<div class="fade-in">
  <div class="head">
    <div class="grow">
      <h2><KeyRound size={18} /> SSH-ключи</h2>
      <p class="muted sub">Ключи на этом компьютере и серверы, которые их принимают. Здесь же можно создать новый ключ и безопасно сменить ключ входа на сервере.</p>
    </div>
    <div class="acts">
      <button class="btn sm" onclick={scan} disabled={scanning} title="Прочитать authorized_keys на всех подключённых серверах"><RefreshCw size={13} class={scanning ? 'spin' : ''} /> Проверить серверы</button>
      <button class="btn sm primary" onclick={openCreate}><Plus size={14} /> Создать ключ</button>
    </div>
  </div>

  <div class="card help">
    <button class="hhead" onclick={() => (showHelp = !showHelp)}>
      {#if showHelp}<ChevronDown size={15} />{:else}<ChevronRight size={15} />{/if}
      <b>Что такое ключ и зачем его менять</b>
    </button>
    {#if showHelp}
      <div style="margin-top:12px">
        <Explain compact items={[
          { tone: 'what', label: 'Что это', text: 'SSH-ключ — это пара файлов. Закрытая часть хранится только на вашем компьютере, открытая (.pub) записывается на сервер. Сервер пускает того, у кого есть закрытая часть. Подобрать её нельзя, в отличие от пароля.' },
          { tone: 'why', label: 'Зачем менять', text: 'Если ноутбук украли, файл ключа мог куда-то утечь или с вами работал человек, которому вы больше не доверяете, — старый ключ надо заменить. Ещё есть простое правило гигиены: менять ключи раз в год-два.' },
          { tone: 'changes', label: 'Как Bastion Terminal меняет ключ', text: 'Сначала добавляет новый ключ, ничего не удаляя. Потом входит на сервер отдельным подключением ТОЛЬКО новым ключом. Если вход удался, переключает профиль сервера на новый ключ и лишь затем убирает старый. Если что-то не получилось — всё остаётся как было.' },
          { tone: 'risk', label: 'Пароль на ключ', text: 'Ключ можно защитить паролем: тогда украденный файл бесполезен без него, а Bastion Terminal будет спрашивать пароль при подключении. Без пароля удобнее, но берегите файл.' },
        ]} />
      </div>
    {/if}
  </div>

  <h3 class="sec">На этом компьютере <span class="muted">{view?.dir ?? ''}</span></h3>
  {#if !view}
    <div class="empty"><div class="pulse muted">Ищу ключи…</div></div>
  {:else if view.keys.length === 0}
    <div class="card muted">Ключей пока нет. Нажмите «Создать ключ» — это займёт секунду.</div>
  {:else}
    <div class="keys">
      {#each view.keys as k (k.fp)}
        <div class="card key" class:weak={!!k.weak}>
          <div class="ktop">
            <span class="kico"><KeyRound size={16} /></span>
            <div class="grow kname">
              <b class="mono">{k.name}</b>
              <div class="muted small">{k.type} · <span class="mono" title={k.fp}>{shortFP(k.fp)}</span>{#if k.comment && k.comment !== k.name} · {k.comment}{/if}</div>
            </div>
            <div class="kacts">
              <button class="btn sm ghost icon" title="Скопировать открытый ключ" onclick={() => copy(k.pub)}><Copy size={13} /></button>
              {#if k.path}<button class="btn sm" onclick={() => openInstall(k)} disabled={online.size === 0} title={online.size ? 'Добавить этот ключ на сервер' : 'Сначала подключитесь к серверу'}><Upload size={13} /> На сервер…</button>{/if}
            </div>
          </div>
          <div class="flags">
            {#if k.path}
              {#if k.encrypted}<span class="pill mint" title="Украденный файл бесполезен без пароля"><Lock size={11} /> защищён паролем</span>
              {:else}<span class="pill dim" title="Любой, кто скопирует файл, сможет им войти"><LockOpen size={11} /> без пароля</span>{/if}
            {/if}
            {#if k.agent}<span class="pill sky" title="Ключ загружен в ssh-agent">в ssh-agent</span>{/if}
            {#if k.created}<span class="muted small">{age(k.created)}</span>{/if}
            {#if k.weak}<span class="pill rose"><AlertTriangle size={11} /> {k.weak}</span>{/if}
          </div>
          <div class="uses">
            {#if k.uses.length === 0}
              <span class="muted small">{anyScanned ? 'Ни один из проверенных серверов этот ключ не принимает.' : 'Нажмите «Проверить серверы», чтобы узнать, где он работает.'}</span>
            {:else}
              <span class="muted small">Работает на:</span>
              {#each k.uses as u (u.server_id)}
                <button class="chip" class:prof={u.profile} onclick={() => openServer(u.server_id)} title={(u.profile ? 'Bastion Terminal входит на этот сервер этим ключом. ' : '') + (u.users.length ? 'Пользователи: ' + u.users.join(', ') : 'Сервер ещё не проверялся')}>
                  <Server size={11} /> {u.server}{#if u.users.length} <span class="muted">· {u.users.join(', ')}</span>{/if}
                </button>
              {/each}
            {/if}
          </div>
        </div>
      {/each}
    </div>
  {/if}

  <h3 class="sec">Серверы</h3>
  {#if view && view.servers.length}
    <div class="card" style="overflow-x:auto">
      <table class="table compact">
        <thead><tr><th>Сервер</th><th>Как входит Bastion Terminal</th><th>Ключей на сервере</th><th>Чужие ключи</th><th></th></tr></thead>
        <tbody>
          {#each view.servers as s (s.id)}
            {@const sv = serverOf(s.id)}
            <tr>
              <td><button class="link" onclick={() => openServer(s.id)}>{s.name}</button>{#if s.online}<span class="pill mint" style="margin-left:6px">онлайн</span>{/if}</td>
              <td>{s.auth}</td>
              <td>{#if s.checked}{s.total} <span class="muted small">· проверено {time(s.checked as any)}</span>{:else}<span class="muted small">не проверялся</span>{/if}</td>
              <td>
                {#if !s.checked}<span class="muted">—</span>
                {:else if s.unknown.length === 0}<span class="muted small">нет</span>
                {:else}
                  <span class="pill amber" title={s.unknown.map((k) => `${k.user}: ${k.comment || 'без подписи'} (${k.type})`).join('\n')}>{s.unknown.length}</span>
                  <span class="muted small">— их нет на этом компьютере: ключи коллег или других ваших устройств</span>
                {/if}
              </td>
              <td style="text-align:right;white-space:nowrap">
                {#if s.online && sv}
                  <button class="btn sm" onclick={() => (switchFor = sv)} title="Новый ключ — на сервер, проверка входа, затем удаление старого"><RotateCw size={13} /> Сменить ключ</button>
                {:else if sv}
                  <button class="btn sm ghost" onclick={() => api.Connect(s.id).catch((e) => toast('error', errText(e)))}>Подключиться</button>
                {/if}
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {:else if view}
    <div class="card muted">Серверов пока нет.</div>
  {/if}
</div>

{#if creating}
  <Modal title="Новый SSH-ключ" onclose={() => (creating = false)}>
    <p class="muted">Bastion Terminal создаст современный ключ Ed25519 в папке <span class="mono">{view?.dir ?? '~/.ssh'}</span>. Существующие файлы не перезаписываются.</p>
    <label class="fld">Имя файла<input class="mono" bind:value={nkName} /></label>
    <label class="fld"><span>Подпись <span class="muted">(видна на сервере рядом с ключом, необязательно)</span></span><input bind:value={nkComment} placeholder="например, ноутбук-2026" /></label>
    <label class="fld"><span>Пароль на ключ <span class="muted">(необязательно)</span></span><input type="password" bind:value={nkPass} autocomplete="new-password" /></label>
    {#if nkPass}<label class="fld">Пароль ещё раз<input type="password" bind:value={nkPass2} autocomplete="new-password" /></label>{/if}
    <p class="muted small">{nkPass ? 'С паролем украденный файл бесполезен. Bastion Terminal будет спрашивать пароль при подключении — его можно запомнить в системной связке ключей.' : 'Без пароля удобнее, но любой, кто скопирует файл, сможет им войти.'}</p>
    {#if nkError && nkName}<p class="bad small">{nkError}</p>{/if}
    {#snippet footer()}
      <button class="btn" onclick={() => (creating = false)}>Отмена</button>
      <button class="btn primary" disabled={!!nkError || nkBusy} onclick={create}>{nkBusy ? 'Создаю…' : 'Создать'}</button>
    {/snippet}
  </Modal>
{/if}

{#if installFor}
  <Modal title="Добавить ключ на сервер" onclose={() => (installFor = null)}>
    <p>Ключ <b class="mono">{installFor.name}</b> будет дописан в список разрешённых ключей пользователя. Ничего не удаляется, Bastion Terminal продолжит входить как раньше.</p>
    <label class="fld">Сервер
      <select bind:value={insServer} onchange={() => (insUser = serverOf(insServer)?.User ?? insUser)}>
        {#each app.servers.filter((s) => s.state === 'online') as s}<option value={s.ID}>{s.Name}</option>{/each}
      </select>
    </label>
    <label class="fld">Пользователь на сервере<input class="mono" bind:value={insUser} /></label>
    <p class="muted small">Чтобы Bastion Terminal сам начал входить этим ключом и убрал старый, используйте «Сменить ключ» в списке серверов.</p>
    {#snippet footer()}
      <button class="btn" onclick={() => (installFor = null)}>Отмена</button>
      <button class="btn primary" disabled={!insServer || !insUser.trim() || insBusy} onclick={install}>{insBusy ? 'Добавляю…' : 'Добавить'}</button>
    {/snippet}
  </Modal>
{/if}

{#if switchFor}
  <SwitchKey server={switchFor} keys={view?.keys ?? []} onclose={(changed) => { switchFor = null; if (changed) setTimeout(load, 1500); }} />
{/if}

<style>
  .head {
    display: flex;
    gap: 14px;
    align-items: flex-start;
    margin-bottom: 14px;
  }
  .head h2 {
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: 18px;
  }
  .sub {
    font-size: 12.5px;
    margin-top: 4px;
    max-width: 760px;
  }
  .acts {
    display: flex;
    gap: 6px;
    flex: none;
  }
  .help {
    margin-bottom: 16px;
  }
  .hhead {
    display: flex;
    gap: 8px;
    align-items: center;
    color: var(--text);
  }
  .sec {
    font-size: 13px;
    margin: 18px 0 8px;
  }
  .sec .muted {
    font-weight: 400;
    font-size: 12px;
    margin-left: 6px;
    text-transform: none;
    letter-spacing: 0;
    font-family: var(--font-mono, monospace);
  }
  .keys {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(min(100%, 420px), 1fr));
    gap: 10px;
  }
  .key {
    margin: 0;
    display: flex;
    flex-direction: column;
    gap: 8px;
    min-width: 0;
  }
  .key.weak {
    border-color: var(--rose);
  }
  .ktop {
    display: flex;
    gap: 10px;
    align-items: flex-start;
    min-width: 0;
  }
  .kico {
    flex: none;
    display: inline-flex;
    width: 30px;
    height: 30px;
    align-items: center;
    justify-content: center;
    border-radius: 8px;
    background: var(--accent-bg);
    color: var(--accent);
  }
  .kname {
    min-width: 0;
  }
  .kname b {
    display: block;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .kacts {
    display: flex;
    gap: 4px;
    flex: none;
  }
  .flags,
  .uses {
    display: flex;
    gap: 6px;
    align-items: center;
    flex-wrap: wrap;
  }
  .small {
    font-size: 12px;
  }
  .chip {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    padding: 2px 8px;
    border-radius: 999px;
    border: 1px solid var(--border);
    font-size: 12px;
    color: var(--text);
  }
  .chip.prof {
    border-color: var(--accent);
    color: var(--accent);
  }
  .link {
    color: var(--text);
    font-weight: 600;
  }
  .link:hover {
    color: var(--accent);
  }
  .fld {
    display: flex;
    flex-direction: column;
    gap: 4px;
    margin-top: 12px;
    font-size: 12.5px;
  }
  .fld input,
  .fld select {
    width: 100%;
  }
  .table :global(.btn svg) {
    flex: none;
  }
</style>
