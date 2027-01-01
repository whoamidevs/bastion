<script lang="ts">
  // The first thing a new user sees: the look, the way out to the internet and
  // the first server. Choices of the look apply at once; the rest is saved at
  // the end. Everything here can be changed later in the settings.
  import { onMount, tick } from 'svelte';
  import { EventsOn } from '../../wailsjs/runtime/runtime';
  import { config } from '../../wailsjs/go/models';
  import { app, toast, errText } from '../lib/state.svelte';
  import { api, refreshInfo, refreshServers } from '../lib/events';
  import { errLines } from '../lib/format';
  import LookPicker from '../components/LookPicker.svelte';
  import SetupPreview from '../components/SetupPreview.svelte';
  import { ArrowLeft, Check, FileDown, Plus, Shield, ShieldCheck, Shuffle } from 'lucide-svelte';

  const steps = ['Внешний вид', 'Подключение', 'Первый сервер'];
  let step = $state(0);
  let torOnly = $state(!!app.info?.settings?.TorOnly);
  let busy = $state(false);
  let importNote = $state('');
  let title = $state<HTMLElement>();

  let torBusy = $state(false);
  let torStep = $state<{ percent: number; way: string } | null>(null);
  let torResult = $state<{ ok: boolean; text: string; raw?: string } | null>(null);
  onMount(() => EventsOn('tor:progress', (p: { percent: number; way: string }) => (torStep = p)));

  async function go(n: number) {
    step = n;
    await tick();
    title?.focus();
  }

  async function checkTor() {
    torBusy = true;
    torStep = torResult = null;
    try {
      torResult = { ok: true, text: await api.TorCheck() };
    } catch (e) {
      const l = errLines(errText(e));
      torResult = { ok: false, text: l?.msg ?? errText(e), raw: l?.raw };
    } finally {
      torBusy = false;
      torStep = null;
    }
  }

  async function save(): Promise<boolean> {
    try {
      await api.SaveSettings(config.Settings.createFrom({ ...app.info?.settings, TorOnly: torOnly, Theme: app.theme, SetupDone: true }));
      await refreshInfo();
      return true;
    } catch (e) {
      toast('error', errText(e));
      return false;
    }
  }

  async function finish(addServer = false) {
    busy = true;
    if (await save()) {
      app.setup = false;
      if (addServer) app.wizard = {};
    }
    busy = false;
  }

  async function importServers() {
    busy = true;
    importNote = '';
    try {
      const n = await api.ImportSSHConfig('');
      if (!n) {
        importNote = 'В файле ~/.ssh/config нет новых серверов. Добавьте сервер вручную.';
        return;
      }
      await refreshServers();
      if (!(await save())) return;
      app.setup = false;
      toast('ok', `Добавлено серверов: ${n}`);
      if (torOnly) toast('warn', 'Чтобы подключиться к добавленным серверам, выберите для них маршрут через Tor.', 10000);
    } catch (e) {
      const text = errText(e);
      importNote = /no such file|cannot find/i.test(text) ? 'На этом компьютере нет файла ~/.ssh/config. Добавьте сервер вручную.' : text;
    } finally {
      busy = false;
    }
  }
</script>

<div class="setup">
  <section class="left">
    <header style="--wails-draggable: drag">
      <span class="brand"><Shield size={18} strokeWidth={2.4} /> Bastion Terminal</span>
      <button class="btn ghost sm" style="--wails-draggable: no-drag" disabled={busy} onclick={() => finish()}>Пропустить настройку</button>
    </header>

    <div class="body">
      <ol class="steps">
        {#each steps as s, i}
          <li class:on={i === step} class:done={i < step} aria-current={i === step ? 'step' : undefined}>
            <button onclick={() => go(i)}>{#if i < step}<Check size={13} strokeWidth={3} />{/if}{s}</button>
          </li>
        {/each}
      </ol>

      {#if step === 0}
        <h1 bind:this={title} tabindex="-1">Сделайте Bastion Terminal своим</h1>
        <p class="lead">Выберите тему: она сразу применится ко всему приложению.</p>
        <LookPicker />
      {:else if step === 1}
        <h1 bind:this={title} tabindex="-1">Как выходить в интернет</h1>
        <p class="lead">От этого зависит, узнает ли сервер ваш настоящий адрес.</p>
        <div class="choices" role="radiogroup" aria-label="Как выходить в интернет">
          <label class="choice" class:on={!torOnly}>
            <input type="radio" name="net" checked={!torOnly} onchange={() => (torOnly = false)} />
            <Shuffle size={20} />
            <span><b>Выбирать для каждого сервера</b>Напрямую, через Tor или прокси. Прямое подключение самое быстрое, но сервер видит ваш адрес.</span>
          </label>
          <label class="choice tor" class:on={torOnly}>
            <input type="radio" name="net" checked={torOnly} onchange={() => (torOnly = true)} />
            <ShieldCheck size={20} />
            <span><b>Только через Tor</b>Bastion Terminal не выходит в интернет мимо Tor, и серверы не видят ваш адрес. Подключение работает медленнее.</span>
          </label>
        </div>
        {#if torOnly}
          <div class="torbox fade-in">
            <p class="muted">{app.info?.own_tor ? 'Tor уже встроен в Bastion Terminal, ставить ничего не нужно.' : 'В этой сборке нет своего Tor. Перед подключением откройте Tor Browser или запустите службу Tor.'}</p>
            <div class="row">
              <button class="btn" onclick={checkTor} disabled={torBusy}>{torBusy ? 'Подключаюсь…' : 'Проверить Tor'}</button>
              <span class="muted" role="status">{#if torBusy}{torStep ? `${torStep.percent}%, ${torStep.way}` : 'Это может занять пару минут. Можно идти дальше.'}{/if}</span>
            </div>
            {#if torResult}
              <p class:ok={torResult.ok} class:bad={!torResult.ok} title={torResult.raw ?? ''}>{torResult.text}</p>
              {#if !torResult.ok && app.info?.own_tor}<p class="muted">Если Tor у вас блокируют, способ обхода можно выбрать в настройках, в разделе «Сеть Tor».</p>{/if}
            {/if}
          </div>
        {/if}
      {:else}
        <h1 bind:this={title} tabindex="-1">Добавьте первый сервер</h1>
        <p class="lead">Понадобятся его адрес, имя пользователя и пароль или ключ. На сам сервер ничего ставить не нужно.</p>
        <div class="choices">
          <button class="choice" disabled={busy} onclick={() => finish(true)}>
            <Plus size={20} />
            <span><b>Ввести данные сервера</b>Если у вас есть письмо от хостинга с адресом и паролем.</span>
          </button>
          <button class="choice" disabled={busy} onclick={importServers}>
            <FileDown size={20} />
            <span><b>Взять из настроек SSH</b>Если вы уже заходили на серверы из терминала и они записаны в ~/.ssh/config.</span>
          </button>
        </div>
        {#if importNote}<p class="warn note" role="status">{importNote}</p>{/if}
      {/if}
    </div>

    <footer>
      {#if step > 0}<button class="btn ghost back" onclick={() => go(step - 1)}><ArrowLeft size={15} /> Назад</button>{/if}
      <span class="grow"></span>
      {#if step < 2}
        <button class="btn primary" onclick={() => go(step + 1)}>Дальше</button>
      {:else}
        <button class="btn" disabled={busy} onclick={() => finish()}>Закончить без сервера</button>
      {/if}
    </footer>
  </section>

  <section class="right">
    <SetupPreview tor={torOnly} />
    <p class="muted">Пример с выдуманными серверами. Всё, что вы выберете, можно поменять в настройках.</p>
  </section>
</div>

<style>
  .setup {
    display: grid;
    grid-template-columns: minmax(440px, 540px) minmax(0, 1fr);
    height: 100vh;
    background: var(--bg-1);
  }
  .left {
    display: flex;
    flex-direction: column;
    min-width: 0;
    min-height: 0;
  }
  header {
    flex: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    height: var(--topbar-h);
    padding: 0 24px 0 32px;
  }
  :global(html[data-os='mac']) header {
    padding-left: 84px; /* room for the macOS traffic lights */
  }
  .brand {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    font-weight: 700;
  }
  .brand > :global(svg) {
    color: var(--accent);
  }
  .body {
    flex: 1;
    min-height: 0;
    overflow: auto;
    padding: 12px 32px 20px;
  }
  .steps {
    list-style: none;
    display: grid;
    grid-template-columns: repeat(3, 1fr);
    gap: 8px;
    margin: 0 0 26px;
    padding: 0;
  }
  .steps button {
    width: 100%;
    display: flex;
    align-items: center;
    gap: 5px;
    padding: 8px 0 0;
    border-top: 3px solid var(--bg-3);
    font-size: 12.5px;
    color: var(--text-3);
    text-align: left;
  }
  .steps .done button {
    border-color: var(--accent);
  }
  .steps .on button {
    border-color: var(--accent);
    color: var(--text);
    font-weight: 600;
  }
  h1 {
    font-size: 27px;
    line-height: 1.2;
    letter-spacing: -0.02em;
    outline: none;
  }
  .lead {
    margin: 6px 0 20px;
    font-size: 14px;
    color: var(--text-2);
  }
  .choices {
    display: grid;
    gap: 10px;
  }
  .choice {
    display: flex;
    gap: 14px;
    align-items: flex-start;
    padding: 16px;
    border: 1px solid var(--border-strong);
    border-radius: var(--radius);
    background: var(--bg);
    text-align: left;
    cursor: pointer;
  }
  .choice:hover {
    border-color: var(--text-3);
  }
  .choice:disabled {
    opacity: 0.5;
  }
  .choice > :global(svg) {
    flex: none;
    margin-top: 1px;
    color: var(--accent);
  }
  .choice.tor > :global(svg) {
    color: var(--violet);
  }
  .choice input {
    position: absolute;
    opacity: 0;
    pointer-events: none;
  }
  .choice.on {
    border-color: var(--accent);
    box-shadow: 0 0 0 1px var(--accent);
  }
  .choice.tor.on {
    border-color: var(--violet);
    box-shadow: 0 0 0 1px var(--violet);
  }
  .choice:focus-within,
  .choice:focus-visible {
    outline: 2px solid var(--text);
    outline-offset: 3px;
  }
  .choice:focus-within:not(:has(:focus-visible)) {
    outline: none;
  }
  .choice span {
    color: var(--text-2);
    font-size: 13px;
    line-height: 1.5;
  }
  .choice b {
    display: block;
    font-size: 14px;
    color: var(--text);
  }
  .torbox {
    display: grid;
    gap: 10px;
    margin-top: 16px;
  }
  .note {
    margin-top: 14px;
  }
  footer {
    flex: none;
    display: flex;
    align-items: center;
    padding: 14px 32px;
    border-top: 1px solid var(--border);
  }
  footer .btn {
    padding: 9px 18px;
  }
  footer .back {
    margin-left: -18px; /* its label lines up with the text above */
  }
  @media (max-height: 700px) {
    .body {
      padding-top: 0;
    }
    .steps {
      margin-bottom: 16px;
    }
    h1 {
      font-size: 23px;
    }
    .lead {
      margin: 4px 0 14px;
    }
  }
  .right {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 16px;
    min-width: 0;
    padding: 32px;
    overflow: hidden;
    background: var(--bg-3);
    border-left: 1px solid var(--border);
  }
  .right p {
    font-size: 12px;
    text-align: center;
  }
</style>
