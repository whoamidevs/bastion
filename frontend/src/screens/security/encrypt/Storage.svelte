<script lang="ts">
  import type { desktop } from '../../../../wailsjs/go/models';
  import { toast, errText, openFiles, openPlaybook } from '../../../lib/state.svelte';
  import { api } from '../../../lib/events';
  import { keychainIn } from '../../../lib/platform';
  import { bytes } from '../../../lib/format';
  import Explain from '../../../components/Explain.svelte';
  import Modal from '../../../components/Modal.svelte';
  import Meter from '../../../components/Meter.svelte';
  import JobView from './JobView.svelte';
  import NewPassword from './NewPassword.svelte';
  import { Lock, LockOpen, KeyRound, FolderOpen, AlertTriangle, Info, Maximize2, Undo2, Trash2, Play } from 'lucide-svelte';

  let { server, v, reload }: { server: desktop.ServerView; v: desktop.CryptInfo; reload: () => Promise<unknown> } = $props();

  type Ask = '' | 'create' | 'close' | 'grow' | 'password' | 'purge' | 'leave' | 'destroy';
  let ask = $state<Ask>('');
  let busy = $state('');
  let err = $state('');
  let password = $state('');
  let fresh = $state('');
  let saved = $state(false);
  let remember = $state(false);
  let aware = $state(false);
  let size = $state(0);
  let off = $state<Record<string, boolean>>({}); // folders the user left out
  let parts = $state(false); // chosen sites only, not the whole of Docker
  let on = $state<Record<string, boolean>>({}); // sites the user chose

  const gb = 1048576;
  const whole = $derived([...v.dirs, ...v.outside]);
  const sites = $derived(v.sites.filter((s) => !s.problem));
  const picked = $derived(sites.filter((s) => on[s.id]));
  const chosen = $derived(parts ? picked.flatMap((s) => s.dirs) : whole.filter((d) => !d.problem && !off[d.path]));
  const insideNames = $derived(v.sites.filter((s) => s.inside).map((s) => s.name));
  const single = $derived(v.mode === 'parts'); // how the existing storage works
  const need = $derived(chosen.reduce((s, d) => s + d.size_kb, 0));
  const minSize = $derived(Math.ceil(need * 1.1 / gb) + 1);
  // The size follows the choice until the user types their own.
  let typed = $state(false);
  const maxSize = $derived(Math.max(0, Math.floor(v.free_kb / gb) - 3));
  const suggested = $derived(Math.max(minSize, Math.min(maxSize, Math.ceil((need * 2) / gb) + 5)));
  const running = $derived(v.job.state === 'running');
  const halfway = $derived(v.state === 'open' && ['created', 'copying', 'switching', 'leaving'].includes(v.phase));
  const locked = $derived(v.state === 'open' && v.phase === 'done' && v.dirs.length > 0);
  const pct = $derived(v.job.kind === 'migrate' && v.expect_kb > 0 && v.job.lines.length < 2 ? Math.min(99, Math.round((v.used_kb / v.expect_kb) * 100)) : 0);
  const files = '/srv/bastion-vault/files';
  // Volumes are known by their names, not by the way to them inside Docker.
  const shortDir = (p: string) => {
    const m = p.match(/\/volumes\/([^/]+)\/_data$/);
    return m ? `том ${/^[0-9a-f]{64}$/.test(m[1]) ? m[1].slice(0, 12) : m[1]}` : p;
  };

  function start(a: Ask) {
    ask = a;
    err = password = fresh = '';
    saved = aware = false;
    remember = v.remembered;
    typed = false;
    if (a === 'grow') size = Math.ceil(v.image_kb / gb) + 5;
  }
  $effect(() => {
    if (ask === 'create' && !typed) size = suggested;
  });
  const what = (d: desktop.CryptDir) =>
    d.owner ? `данные «${d.owner}»` : d.path === '/data/coolify' ? 'настройки, пароли и ключи Coolify' : d.path.includes('containerd') ? 'образы контейнеров' : 'сайты и базы в Docker';
  async function run(what: string, fn: () => Promise<unknown>, done = '') {
    busy = what;
    err = '';
    try {
      await fn();
      ask = '';
      password = fresh = '';
      if (done) toast('ok', done, 8000);
      await reload();
    } catch (e) {
      err = errText(e);
      if (!ask && what !== 'open') toast('error', err, 10000);
    } finally {
      busy = '';
    }
  }
  const open = () => run('open', () => api.EncryptOpen(server.ID, password, remember), v.docker && v.dirs.length ? 'Хранилище открыто. Сайты поднимутся в течение минуты.' : 'Хранилище открыто.');
  const create = () =>
    run('create', () => api.EncryptCreate(server.ID, password, size, chosen.map((d) => d.path), parts, remember), chosen.length ? 'Хранилище создано, переношу данные.' : 'Хранилище создано.');
  const createOK = $derived([...password].length >= 12 && saved && aware && (!parts || chosen.length > 0) && size >= minSize && size <= maxSize);
</script>

<div class="card" class:alarm={v.state === 'closed'}>
  <div class="en-top">
    <span class="en-ico" class:on={locked} class:shut={v.state === 'closed'}>{#if v.state === 'open'}<LockOpen size={18} />{:else}<Lock size={18} />{/if}</span>
    <div class="grow">
      <h3>Зашифрованное хранилище</h3>
      <p class="muted en-small">
        {#if v.state === 'none'}Не создано: сайты, базы и пароли лежат на диске открыто
        {:else if v.state === 'closed'}Закрыто{!v.dirs.length ? '' : single ? `: пока вы не введёте пароль, не ${insideNames.length === 1 ? 'работает' : 'работают'} ${insideNames.join(', ') || 'выбранные сайты'}` : ': сайты не работают, пока вы не введёте пароль'}
        {:else if locked}Открыто и работает. После перезагрузки сервера понадобится пароль
        {:else}Открыто{/if}
      </p>
    </div>
  </div>

  {#if v.state === 'closed'}
    <form class="unlock" onsubmit={(e) => { e.preventDefault(); void open(); }}>
      {#if v.remembered}
        <button class="btn primary" type="submit" disabled={!!busy}><KeyRound size={15} /> {busy === 'open' ? 'Открываю…' : 'Открыть сохранённым паролем'}</button>
        <span class="muted en-small">Пароль сохранён {keychainIn}.</span>
        <button class="btn ghost sm" type="button" onclick={() => run('forget', () => api.EncryptForget(server.ID))}>забыть</button>
      {:else}
        <input type="password" class="mono" bind:value={password} placeholder="Пароль хранилища" autocomplete="off" aria-label="Пароль хранилища" />
        <button class="btn primary" type="submit" disabled={!password || !!busy}><LockOpen size={15} /> {busy === 'open' ? 'Открываю…' : 'Открыть'}</button>
        <label class="en-chk"><input type="checkbox" bind:checked={remember} /> <span>Запомнить {keychainIn}</span></label>
      {/if}
    </form>
    {#if err}<p class="bad en-small selectable">{err}</p>{/if}
    <p class="muted en-small hint"><Info size={12} /> <span>Вводите пароль только здесь или по SSH командой <span class="mono selectable">sudo bastion-vault open</span>. В веб-консоли на сайте хостера не вводите: там его могут записать.</span></p>
  {:else if v.state === 'none'}
    <Explain
      items={[
        { tone: 'what', label: 'Что это', text: 'Большой зашифрованный файл на диске сервера. Внутрь можно перенести Docker и Coolify целиком или только выбранные сайты и ботов. Прочитать его можно только с вашим паролем. На самом сервере пароль не хранится.' },
        { tone: 'why', label: 'Зачем', text: 'Хостер, его сотрудник или покупатель списанного диска может снять копию вашего диска или снимка сервера. Без пароля в ней ничего не прочесть.' },
        { tone: 'changes', label: 'Что изменится', text: 'После каждой перезагрузки сервера сайты из хранилища не поднимутся, пока вы не введёте пароль здесь, в Bastion Terminal. Сам сервер и вход по SSH будут работать как обычно.' },
        { tone: 'risk', label: 'Чего это не даёт', text: 'Пока хранилище открыто, ключ находится в памяти сервера, и хостер технически может снять её копию. Полностью от хостера защищает только собственное оборудование. А если вы забудете пароль, данные не вернёт никто.' },
      ]}
    />
    {#if v.problem}
      <p class="en-warnline"><AlertTriangle size={14} /> <span>{v.problem}</span></p>
    {:else}
      <div class="row en-act"><button class="btn primary" onclick={() => start('create')}><Lock size={15} /> Создать хранилище…</button></div>
    {/if}
  {/if}

  {#if v.job.state && v.state !== 'closed' && (running || v.job.state !== 'ok')}
    <div class="en-box">
      <b>{v.job.kind === 'leave' ? 'Возврат данных' : v.job.kind === 'resume' ? 'Запуск сайтов' : v.job.kind === 'purge' ? 'Удаление старой копии' : 'Перенос данных в хранилище'}</b>
      <JobView job={v.job} {pct} />
      {#if running}<p class="muted en-small" style="margin-top:8px">Можно закрыть Bastion Terminal: сервер закончит сам.</p>
      {:else if v.job.state === 'broken'}<p class="bad en-small">Работа прервалась, например из-за перезагрузки. Данные целы.</p>{/if}
    </div>
  {/if}

  {#if v.state === 'open'}
    {#if halfway && !running}
      <div class="en-box en-warnbox">
        <AlertTriangle size={16} />
        <div class="grow">
          <b>{v.phase === 'leaving' ? 'Возврат данных не закончен' : 'Данные ещё не перенесены'}</b>
          <p class="muted en-small">{v.phase === 'leaving' || v.phase === 'switching' ? 'Работа остановилась на середине. Нажмите «Продолжить», чтобы довести её до конца.' : 'Хранилище готово, но сайты пока работают со старых открытых папок. Во время переноса они ненадолго остановятся.'}</p>
        </div>
        <button class="btn primary" disabled={!!busy} onclick={() => run('continue', () => api.EncryptContinue(server.ID))}><Play size={14} /> Продолжить</button>
      </div>
    {/if}
    {#if v.missing.length && !running}
      <div class="en-box en-warnbox">
        <AlertTriangle size={16} />
        <div class="grow"><b>Поднялись не все контейнеры</b><p class="muted en-small">Не работают: <span class="mono">{v.missing.join(', ')}</span>. Посмотрите их логи на вкладке Docker. Старую копию пока не удаляйте.</p></div>
      </div>
    {/if}
    {#if v.plain && v.phase === 'done' && v.dirs.length && !running}
      <div class="en-box en-warnbox">
        <AlertTriangle size={16} />
        <div class="grow">
          <b>Старая открытая копия ещё на диске</b>
          <p class="muted en-small">Bastion Terminal оставил её на случай, если что-то пойдёт не так. Проверьте, что сайты и базы работают, и удалите её: пока она лежит, шифрование ничего не скрывает.</p>
        </div>
        <button class="btn danger" onclick={() => start('purge')}><Trash2 size={14} /> Удалить…</button>
      </div>
    {/if}
    {#if v.auto_reboot && v.dirs.length}
      <p class="en-warnline">
        <AlertTriangle size={14} />
        <span>На сервере включена автоматическая перезагрузка после обновлений. Если она случится ночью, сайты будут лежать до вашего пароля. <button class="en-link" onclick={() => openPlaybook('auto-updates-apt', { auto_reboot: 'false' })}>Выключить</button></span>
      </p>
    {/if}

    <div class="facts">
      <Meter label="Занято в хранилище" value={v.used_kb + v.vault_free_kb ? (v.used_kb / (v.used_kb + v.vault_free_kb)) * 100 : 0} detail={`${bytes(v.used_kb * 1024)} из ${bytes(v.image_kb * 1024)}`} />
      {#if v.dirs.length}
        <div class="en-small inside"><span class="muted">{v.phase === 'done' ? 'Внутри:' : 'Будет внутри:'}</span>{#if single && insideNames.length}{#each insideNames as n}<span class="pill dim">{n}</span>{/each}{:else}{#each v.dirs as d}<span class="pill dim mono">{d.path}</span>{/each}{/if}</div>
        {#if single}<p class="en-small muted">Остальные сайты лежат на диске открыто и от пароля не зависят. Чтобы поменять набор, верните данные обратно, удалите хранилище и создайте новое.</p>{/if}
      {/if}
      <p class="en-small muted">Свои файлы, которые нужно прятать, кладите в папку <span class="mono selectable">{files}</span> <button class="btn ghost sm" onclick={() => openFiles(files)}><FolderOpen size={13} /> открыть</button></p>
    </div>
    <div class="row en-act">
      <button class="btn sm" disabled={running || !!busy} onclick={() => start('close')}><Lock size={13} /> Закрыть</button>
      <button class="btn sm" disabled={running || !!busy} onclick={() => start('grow')}><Maximize2 size={13} /> Увеличить</button>
      <button class="btn sm" disabled={running || !!busy} onclick={() => start('password')}><KeyRound size={13} /> Сменить пароль</button>
      {#if v.dirs.length && v.phase === 'done'}<button class="btn sm" disabled={running || !!busy} onclick={() => start('leave')}><Undo2 size={13} /> Вернуть данные обратно</button>
      {:else if !['switching', 'leaving'].includes(v.phase)}<button class="btn sm" disabled={running || !!busy} onclick={() => start('destroy')}><Trash2 size={13} /> Удалить хранилище</button>{/if}
      {#if v.remembered}<button class="btn ghost sm" onclick={() => run('forget', () => api.EncryptForget(server.ID), 'Пароль забыт.')}>Забыть сохранённый пароль</button>{/if}
    </div>
  {/if}
</div>

{#snippet error()}{#if err}<p class="bad en-small selectable" style="margin-top:10px">{err}</p>{/if}{/snippet}

{#if ask === 'create'}
  <Modal title="Создать зашифрованное хранилище" width={680} onclose={busy ? undefined : () => (ask = '')}>
    <div class="en-form">
      <section>
        <h4>Что перенести</h4>
        {#if v.sites.length}
          <div class="modes" role="radiogroup" aria-label="Что перенести">
            <label class:on={!parts}><input type="radio" name="vault-mode" checked={!parts} onchange={() => (parts = false)} /> Всё целиком</label>
            <label class:on={parts}><input type="radio" name="vault-mode" checked={parts} onchange={() => (parts = true)} /> Отдельные сайты и боты</label>
          </div>
        {/if}
        {#if parts}
          <p class="muted en-small">Пароль после перезагрузки понадобится только выбранным, остальные поднимутся сами.</p>
          <div class="sites">
            {#each v.sites as s (s.id)}
              <label class="en-chk" class:dimmed={!!s.problem}><input type="checkbox" checked={!s.problem && !!on[s.id]} disabled={!!s.problem} onchange={(e) => (on[s.id] = e.currentTarget.checked)} />
                <span><b>{s.name}</b> <span class="muted">{s.size_kb ? `· ${bytes(s.size_kb * 1024)}` : ''}{s.running ? '' : ' · остановлен'}</span>
                  <br /><span class="muted en-small">{#if s.problem}{s.problem}{:else}{s.containers.length > 1 ? `Контейнеры: ${s.containers.join(', ')}. ` : ''}Папки: <span class="mono">{s.dirs.map((d) => shortDir(d.path)).join(', ')}</span>{/if}</span></span></label>
            {/each}
          </div>
          <p class="warn en-small limits"><AlertTriangle size={13} /> <span>Прячутся базы и файлы выбранных сайтов. Код, логи и переменные контейнеров, в том числе токены ботов и пароли от баз, Docker хранит в своих папках: они останутся открытыми. Чтобы спрятать и их, выберите «Всё целиком».</span></p>
        {:else}
        {#each whole as d (d.path)}
          <label class="en-chk"><input type="checkbox" checked={!d.problem && !off[d.path]} disabled={!!d.problem} onchange={(e) => (off[d.path] = !e.currentTarget.checked)} />
            <span><span class="mono">{d.path}</span> <span class="muted">· {bytes(d.size_kb * 1024)} · {what(d)}</span>{#if d.problem}<br /><span class="warn en-small">{d.problem} Перенести не получится.</span>{/if}</span></label>
        {:else}
          <p class="muted en-small">Docker и Coolify на сервере нет. Хранилище будет обычной зашифрованной папкой для ваших файлов: <span class="mono">{files}</span></p>
        {/each}
        {#if Object.values(off).some(Boolean)}<p class="warn en-small">То, что вы не отметили, останется на диске открытым.</p>{/if}
        {/if}
      </section>
      <section>
        <h4>Размер</h4>
        <div class="row"><input type="number" class="en-num" min={minSize} max={maxSize} bind:value={size} oninput={() => (typed = true)} aria-label="Размер в гигабайтах" /> ГБ <span class="muted en-small">от {minSize} до {maxSize}. Позже можно увеличить, уменьшить нельзя</span></div>
        {#if maxSize < minSize}<p class="bad en-small">На диске не хватает места: на время переноса нужны и старая копия, и новая. Освободите место или увеличьте диск у хостера.</p>{/if}
      </section>
      <NewPassword bind:value={password} bind:saved label="Пароль хранилища" lost="Я сохранил пароль в надёжном месте, не на этом сервере. Если он потеряется, данные не вернёт никто, даже Bastion Terminal." />
      <label class="en-chk"><input type="checkbox" bind:checked={remember} /> <span>Сохранить пароль ещё и {keychainIn}, чтобы открывать хранилище одной кнопкой</span></label>
      <label class="en-chk"><input type="checkbox" bind:checked={aware} /> <span>Понимаю: после каждой перезагрузки сервера {parts ? 'выбранные сайты' : 'сайты'} не поднимутся, пока я не введу пароль{chosen.length ? '. Сейчас, во время переноса, они остановятся на несколько минут' : ''}</span></label>
      {#if v.live_restore && chosen.length && !parts}<p class="warn en-small">В Docker включён live-restore: перенос не начнётся, пока его не выключить в /etc/docker/daemon.json.</p>{/if}
      {@render error()}
    </div>
    {#snippet footer()}
      <button class="btn" disabled={!!busy} onclick={() => (ask = '')}>Отмена</button>
      <button class="btn primary" disabled={!createOK || !!busy} onclick={create}>{busy ? 'Создаю, это займёт до пары минут…' : chosen.length ? 'Создать и перенести' : 'Создать'}</button>
    {/snippet}
  </Modal>
{:else if ask === 'close'}
  <Modal title="Закрыть хранилище?" onclose={() => (ask = '')}>
    <p>{v.dirs.length && single ? `Остановятся: ${insideNames.join(', ')}. Они не будут работать, пока вы снова не введёте пароль. Остальные сайты это не затронет.` : v.dirs.length ? 'Docker остановится, и все сайты перестанут работать, пока вы снова не введёте пароль.' : 'Файлы внутри станут недоступны, пока вы снова не введёте пароль.'}</p>
    {@render error()}
    {#snippet footer()}<button class="btn" onclick={() => (ask = '')}>Отмена</button><button class="btn danger" disabled={!!busy} onclick={() => run('close', () => api.EncryptClose(server.ID))}><Lock size={14} /> {busy ? 'Закрываю…' : 'Закрыть'}</button>{/snippet}
  </Modal>
{:else if ask === 'grow'}
  {@const cur = Math.round(v.image_kb / gb)}
  {@const top = cur + Math.max(0, Math.floor(v.free_kb / gb) - 3)}
  <Modal title="Увеличить хранилище" onclose={() => (ask = '')}>
    <div class="en-form">
      <div class="row"><input type="number" class="en-num" min={cur + 1} max={top} bind:value={size} aria-label="Новый размер в гигабайтах" /> ГБ <span class="muted en-small">сейчас {cur}, можно до {top}</span></div>
      <input type="password" class="mono" bind:value={password} placeholder="Пароль хранилища" autocomplete="off" aria-label="Пароль хранилища" />
      <p class="muted en-small">Сайты при этом не останавливаются.</p>
      {@render error()}
    </div>
    {#snippet footer()}<button class="btn" onclick={() => (ask = '')}>Отмена</button><button class="btn primary" disabled={!!busy || !password || size <= cur || size > top} onclick={() => run('grow', () => api.EncryptGrow(server.ID, password, size), 'Хранилище увеличено.')}>{busy ? 'Увеличиваю…' : 'Увеличить'}</button>{/snippet}
  </Modal>
{:else if ask === 'password'}
  <Modal title="Сменить пароль хранилища" width={640} onclose={() => (ask = '')}>
    <div class="en-form">
      <input type="password" class="mono" bind:value={password} placeholder="Нынешний пароль" autocomplete="off" aria-label="Нынешний пароль" />
      <NewPassword bind:value={fresh} bind:saved label="Новый пароль" lost="Я сохранил новый пароль в надёжном месте, не на этом сервере." />
      <p class="muted en-small">Копии диска, снятые раньше, открываются прежним паролем. Если он мог утечь, создайте хранилище заново.</p>
      {@render error()}
    </div>
    {#snippet footer()}<button class="btn" onclick={() => (ask = '')}>Отмена</button><button class="btn primary" disabled={!!busy || !password || !saved || [...fresh].length < 12} onclick={() => run('password', () => api.EncryptPassword(server.ID, password, fresh), 'Пароль изменён.')}>{busy ? 'Меняю…' : 'Сменить'}</button>{/snippet}
  </Modal>
{:else if ask === 'purge'}
  <Modal title="Удалить старую открытую копию?" danger onclose={() => (ask = '')}>
    <p>Будут безвозвратно удалены папки, из которых переехали данные:</p>
    <p class="mono en-small">{#each v.dirs as d}{d.path}.bastion-plain<br />{/each}</p>
    <p class="muted">Вернуться к ним будет нельзя. Снимки сервера, которые хостер сделал раньше, Bastion Terminal удалить не может: удалите их в личном кабинете хостера сами.</p>
    <label class="en-chk" style="margin-top:12px"><input type="checkbox" bind:checked={aware} /> <span>Я открыл сайты и убедился, что всё работает</span></label>
    {@render error()}
    {#snippet footer()}<button class="btn" onclick={() => (ask = '')}>Отмена</button><button class="btn danger" disabled={!aware || !!busy} onclick={() => run('purge', () => api.EncryptPurge(server.ID))}><Trash2 size={14} /> Удалить навсегда</button>{/snippet}
  </Modal>
{:else if ask === 'leave'}
  <Modal title="Вернуть данные на обычный диск?" danger onclose={() => (ask = '')}>
    <p>{single ? 'Данные выбранных сайтов' : 'Docker и Coolify'} переедут обратно в открытые папки, и прочитать их сможет любой, у кого есть копия диска. Сайты ненадолго остановятся. Пароль после перезагрузки больше не понадобится.</p>
    {@render error()}
    {#snippet footer()}<button class="btn" onclick={() => (ask = '')}>Отмена</button><button class="btn danger" disabled={!!busy} onclick={() => run('leave', () => api.EncryptLeave(server.ID))}><Undo2 size={14} /> Вернуть</button>{/snippet}
  </Modal>
{:else if ask === 'destroy'}
  <Modal title="Удалить хранилище?" danger onclose={() => (ask = '')}>
    <p>{v.dirs.length ? 'Сайты и базы это не затронет: они ещё не перенесены.' : 'Рабочих данных Docker в хранилище нет.'}</p>
    {#if v.files}<p class="bad" style="margin-top:8px">В папке <span class="mono">{files}</span> лежат ваши файлы ({v.files}). Они пропадут безвозвратно.</p>{/if}
    {#if v.backup}<p class="muted" style="margin-top:8px">Копии в другое место тоже выключатся: их пароли лежат в хранилище. Уже отправленные копии останутся.</p>{/if}
    <label class="en-chk" style="margin-top:12px"><input type="checkbox" bind:checked={aware} /> <span>Удалить хранилище и всё, что внутри</span></label>
    {@render error()}
    {#snippet footer()}<button class="btn" onclick={() => (ask = '')}>Отмена</button><button class="btn danger" disabled={!aware || !!busy} onclick={() => run('destroy', () => api.EncryptDestroy(server.ID), 'Хранилище удалено.')}><Trash2 size={14} /> Удалить</button>{/snippet}
  </Modal>
{/if}

<style>
  .alarm {
    border-color: var(--rose);
  }
  .unlock {
    display: flex;
    gap: 8px;
    align-items: center;
    flex-wrap: wrap;
    margin-top: 12px;
  }
  .unlock > input {
    flex: 1 1 240px;
    max-width: 380px;
    min-width: 0;
  }
  .hint {
    display: flex;
    gap: 6px;
    margin-top: 10px;
    max-width: 85ch;
  }
  .hint > :global(svg) {
    flex: none;
    margin-top: 2px;
  }
  .inside {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    align-items: center;
  }
  .modes {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 8px;
  }
  .modes label {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 9px 12px;
    border: 1px solid var(--border-strong);
    border-radius: var(--radius);
    cursor: pointer;
  }
  .modes label.on {
    border-color: var(--accent);
    background: var(--accent-bg);
  }
  .sites {
    display: grid;
    gap: 10px;
    max-height: 300px;
    overflow: auto;
    padding: 10px 12px;
    border: 1px solid var(--border);
    border-radius: var(--radius);
    overflow-wrap: anywhere;
  }
  .dimmed {
    opacity: 0.6;
    cursor: default;
  }
  .limits {
    display: flex;
    gap: 6px;
  }
  .limits > :global(svg) {
    flex: none;
    margin-top: 2px;
  }
  .facts {
    display: grid;
    gap: 10px;
    margin-top: 12px;
    max-width: 760px;
  }
</style>
