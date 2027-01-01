<script lang="ts">
  // «Новый сервер за 5 минут»: the basic protection of a fresh VPS in one go —
  // key login, a separate admin (optional), passwords off, firewall, fail2ban,
  // automatic security updates. Every step reuses the normal playbook with its
  // plan, backup and auto-rollback; steps that can cut access are confirmed by
  // a brand-new login before the next one starts.
  import type { desktop } from '../../wailsjs/go/models';
  import { toast, errText, openPlaybook } from '../lib/state.svelte';
  import { api } from '../lib/events';
  import { errLines } from '../lib/format';
  import Modal from './Modal.svelte';
  import { Rocket, CheckCircle2, XCircle, Circle, Loader2, MinusCircle, KeyRound, UserPlus, Lock, BrickWall, ShieldBan, RefreshCcw } from 'lucide-svelte';

  let { server, onclose }: { server: desktop.ServerView; onclose: () => void } = $props();

  type StepID = 'key' | 'user' | 'ssh' | 'firewall' | 'fail2ban' | 'updates';
  type Status = 'wait' | 'run' | 'confirm' | 'done' | 'already' | 'skip' | 'fail' | 'na';
  type Step = { id: StepID; title: string; what: string; icon: any; playbook?: string; optional?: boolean; on: boolean; status: Status; note: string };

  let info = $state<desktop.LoginInfo | null>(null);
  let keys = $state<desktop.LocalKey[]>([]);
  let loadErr = $state('');
  let phase = $state<'setup' | 'running' | 'stopped' | 'finished'>('setup');
  let current = $state(-1);
  let error = $state('');

  // Settings
  let keyMode = $state<'new' | 'existing'>('new');
  let keyExisting = $state('');
  let username = $state('admin');
  let ports = $state('');
  let openNow = $state<string[]>([]);
  let profilePath = $state(''); // the key the key step switched Bastion to

  let steps = $state<Step[]>([
    { id: 'key', icon: KeyRound, title: 'Вход по ключу', on: true, status: 'wait', note: '',
      what: 'Bastion Terminal создаёт для этого сервера ключ — длинный секретный файл на вашем компьютере — и записывает его открытую часть на сервер. Дальше Bastion Terminal входит по ключу, а не по паролю. Подобрать ключ, в отличие от пароля, невозможно.' },
    { id: 'user', icon: UserPlus, title: 'Отдельный администратор', playbook: 'sudo-user', optional: true, on: false, status: 'wait', note: '',
      what: 'Создаёт обычного пользователя с правами администратора и тем же ключом. Работать под ним безопаснее, чем под root: права администратора включаются только по команде sudo. Bastion Terminal проверит, что этим пользователем можно войти.' },
    { id: 'ssh', icon: Lock, title: 'Только по ключам — пароли выключены', playbook: 'ssh-hardening', on: true, status: 'wait', note: '',
      what: 'Выключает вход по паролю и ограничивает число попыток. После этого боты, которые круглосуточно перебирают пароли, ничего не добьются. Перед этим Bastion Terminal убеждается, что вход по ключу работает, а после — подтверждает изменения новым входом.' },
    { id: 'firewall', icon: BrickWall, title: 'Фаервол', playbook: 'firewall', on: true, status: 'wait', note: '',
      what: 'Включает «охранника», который пропускает на сервер только SSH и порты, которые вы укажете (например, сайт). Всё остальное — базы данных, панели, тестовые программы — снаружи станет не видно. SSH разрешается первым, до включения.' },
    { id: 'fail2ban', icon: ShieldBan, title: 'Блокировка подбора паролей', playbook: 'fail2ban', on: true, status: 'wait', note: '',
      what: 'Ставит fail2ban: адрес, с которого много раз подряд ошиблись при входе, блокируется на час. Ваш адрес в блокировку не попадёт.' },
    { id: 'updates', icon: RefreshCcw, title: 'Автоматические обновления безопасности', playbook: 'auto-updates-apt', on: true, status: 'wait', note: '',
      what: 'Сервер сам ставит исправления безопасности каждый день. Большинство взломов идут через дыры, которые давно закрыты обновлениями, — просто их никто не поставил.' },
  ]);

  const slug = (s: string) => s.toLowerCase().replace(/[^a-z0-9]+/g, '_').replace(/^_+|_+$/g, '').slice(0, 24) || 'server';

  $effect(() => {
    void (async () => {
      try {
        const [li, kv] = await Promise.all([api.LoginInfo(server.ID), api.Keys()]);
        info = li;
        keys = (kv.keys ?? []).filter((k) => k.path);
        keyExisting = keys[0]?.path ?? '';
        if (!keys.length) keyMode = 'new';
        const st = (id: StepID) => steps.find((s) => s.id === id)!;
        if (li.key_login) {
          st('key').status = 'already';
          st('key').note = 'Bastion Terminal уже входит по ключу.';
        }
        if (!li.is_root) {
          st('user').on = false;
          st('user').status = 'na';
          st('user').note = `Bastion Terminal уже входит не под root, а как ${li.user}.`;
        }
        if (!li.apt) {
          for (const id of ['firewall', 'updates'] as StepID[]) {
            st(id).on = false;
            st(id).status = 'na';
            st(id).note = 'Этот шаг пока умеет только Ubuntu и Debian.';
          }
        }
      } catch (e) {
        loadErr = errText(e);
      }
      try {
        const ex = await api.Exposure(server.ID);
        const pub = (ex.ports ?? []).filter((p) => !p.ssh && p.verdict !== 'local' && p.verdict !== 'internal' && p.proto.startsWith('tcp'));
        openNow = [...new Set(pub.map((p) => `${p.port} (${p.process || '?'})`))];
        const web = [...new Set(pub.filter((p) => p.port === 80 || p.port === 443).map((p) => `${p.port}/tcp`))];
        if (!ports) ports = web.join(',');
      } catch {
        /* the hint is optional */
      }
    })();
  });

  function pubOfProfile(): string {
    const kf = (profilePath || server.KeyFile || '').replace(/^~[\\/]/, '');
    const k = (kf && keys.find((x) => (x.path ?? '').endsWith(kf))) || keys.find((x) => x.uses.some((u) => u.server_id === server.ID && u.profile));
    return k?.pub ?? '';
  }

  const userOk = $derived(/^[a-z_][a-z0-9_-]{0,31}$/.test(username) && username !== 'root');
  const portsOk = $derived(ports.trim() === '' || /^\d{1,5}(\/(tcp|udp))?(\s*,\s*\d{1,5}(\/(tcp|udp))?)*$/.test(ports.trim()));
  const nothing = $derived(steps.every((s) => !s.on || s.status === 'already' || s.status === 'na'));

  async function playbookStep(s: Step, vars: Record<string, string>) {
    s.note = 'Смотрю, что уже сделано…';
    const plan = await api.Plan(server.ID, s.playbook!, vars);
    if (plan.blockers?.length) throw new Error(plan.blockers.join(' '));
    if (plan.no_changes) {
      s.status = 'already';
      s.note = 'Уже было сделано — ничего не меняю.';
      return;
    }
    s.note = 'Применяю: сначала резервная копия, потом изменения…';
    const run = await api.Apply(server.ID, s.playbook!, vars);
    if (run.error) throw new Error(run.error);
    if (!run.confirmed) {
      s.status = 'confirm';
      s.note = 'Проверяю новым входом, что доступ не потерян…';
      const r = await api.ConfirmRun(run.id);
      if (r.error) throw new Error(r.error + ' Если доступ действительно пропал, сервер сам вернёт прежние настройки через несколько минут.');
    }
    s.status = 'done';
    s.note = run.confirmed ? 'Готово.' : 'Готово, подтверждено новым входом.';
  }

  async function runStep(s: Step) {
    s.status = 'run';
    s.note = '';
    switch (s.id) {
      case 'key': {
        let path = keyExisting;
        if (keyMode === 'new') {
          const d = new Date();
          const base = `bastion_${slug(server.Name)}_${d.getFullYear()}${String(d.getMonth() + 1).padStart(2, '0')}${String(d.getDate()).padStart(2, '0')}`;
          let k: desktop.LocalKey | null = null;
          for (let i = 0; i < 5 && !k; i++) {
            try {
              k = await api.GenerateKey(i ? `${base}_${i + 1}` : base, '', '');
            } catch (e) {
              if (!errText(e).includes('уже есть')) throw e;
            }
          }
          if (!k) throw new Error('Не удалось подобрать имя для файла ключа.');
          path = k.path ?? '';
          keys = [...keys, k];
          s.note = `Создан ключ ${k.name}. Записываю его на сервер…`;
        }
        const r = await api.SwitchKey(server.ID, path, false);
        if (r.error) throw new Error(r.error);
        profilePath = path;
        const kv = await api.Keys();
        keys = (kv.keys ?? []).filter((k) => k.path);
        s.status = 'done';
        s.note = 'Вход по ключу работает, Bastion Terminal переключён на него.';
        return;
      }
      case 'user': {
        const pub = pubOfProfile();
        if (!pub) throw new Error('Не нашёл открытую часть ключа, которым входит Bastion Terminal. Создайте пользователя на вкладке «Плейбуки».');
        await playbookStep(s, { username, pubkey: pub, nopasswd_sudo: 'true' });
        s.status = 'run';
        s.note = `Проверяю, что можно войти как ${username}…`;
        await api.ProveLogin(server.ID, username);
        s.status = 'done';
        s.note = `Готово: можно входить как ${username} тем же ключом.`;
        return;
      }
      case 'ssh':
        return playbookStep(s, { kbd_interactive: info?.code_after_key ? 'yes' : 'no' });
      case 'firewall':
        return playbookStep(s, { allow_ports: ports.replace(/\s+/g, '') });
      default:
        return playbookStep(s, {});
    }
  }

  async function go(from = 0) {
    phase = 'running';
    error = '';
    for (let i = from; i < steps.length; i++) {
      const s = steps[i];
      if (!s.on || s.status === 'already' || s.status === 'na' || s.status === 'done') {
        if (!s.on && s.status === 'wait') s.status = 'skip';
        continue;
      }
      current = i;
      try {
        await runStep(s);
      } catch (e) {
        s.status = 'fail';
        error = errText(e);
        s.note = '';
        phase = 'stopped';
        return;
      }
    }
    current = -1;
    phase = 'finished';
    toast(skipped ? 'info' : 'ok', skipped ? `${server.Name}: готово, пропущено шагов: ${skipped}` : `${server.Name}: базовая защита настроена`, 7000);
  }

  function skipFailed() {
    const s = steps[current];
    s.status = 'skip';
    s.note = 'Пропущено.';
    void go(current + 1);
  }

  const skipped = $derived(steps.filter((s) => s.status === 'skip').length);
  const icon: Record<string, any> = { done: CheckCircle2, already: CheckCircle2, fail: XCircle, skip: MinusCircle, na: MinusCircle, run: Loader2, confirm: Loader2, wait: Circle };
  const label: Record<string, string> = { done: 'сделано', already: 'уже было', fail: 'ошибка', skip: 'пропущено', na: 'не нужно', run: 'идёт', confirm: 'проверка входа', wait: '' };
</script>

<Modal title="Новый сервер за 5 минут — {server.Name}" width={720} onclose={phase === 'running' ? undefined : onclose}>
  {#if phase === 'setup'}
    <p class="lead">Одна кнопка — и сервер получает базовую защиту, которую обычно настраивают руками полдня. Шаги идут по очереди. Каждый сначала смотрит, что уже сделано, делает резервную копию и только потом меняет настройки. Шаги, которые могут закрыть доступ, Bastion Terminal подтверждает новым входом. Если вход не прошёл, сервер сам откатит изменения.</p>
    {#if loadErr}<p class="bad">{loadErr}</p>{/if}
  {/if}

  <div class="steps">
    {#each steps as s, i (s.id)}
      {@const I = icon[s.status] ?? Circle}
      <div class="step {s.status}" class:off={!s.on && s.status !== 'na'} class:cur={i === current}>
        <div class="shead">
          {#if phase === 'setup' && s.status !== 'na' && s.status !== 'already'}
            <input type="checkbox" bind:checked={s.on} title={s.on ? 'Шаг будет выполнен' : 'Шаг будет пропущен'} />
          {:else}
            <span class="st"><I size={16} class={s.status === 'run' || s.status === 'confirm' ? 'spin' : ''} /></span>
          {/if}
          <span class="sico"><s.icon size={15} /></span>
          <b class="grow">{s.title}{#if s.optional}<span class="muted small">&nbsp;· по желанию</span>{/if}</b>
          {#if label[s.status]}<span class="pill {s.status === 'fail' ? 'rose' : s.status === 'done' || s.status === 'already' ? 'mint' : 'dim'}">{label[s.status]}</span>{/if}
        </div>
        {#if phase === 'setup' && s.status !== 'na'}
          <p class="what">{s.what}</p>
          {#if s.id === 'key' && s.on && s.status === 'wait'}
            <div class="opts">
              <label><input type="radio" bind:group={keyMode} value="new" /> создать новый ключ для этого сервера <span class="muted">(рекомендуется)</span></label>
              <label class:dis={!keys.length}><input type="radio" bind:group={keyMode} value="existing" disabled={!keys.length} /> взять существующий</label>
              {#if keyMode === 'existing'}
                <select bind:value={keyExisting}>{#each keys as k}<option value={k.path}>{k.name} · {k.type}</option>{/each}</select>
              {/if}
            </div>
          {/if}
          {#if s.id === 'user' && s.on}
            <div class="opts">
              <label class="fld">Имя пользователя<input class="mono" bind:value={username} /></label>
              {#if !userOk}<p class="bad small">Строчные латинские буквы, цифры, «_» и «-», не root</p>{/if}
              <p class="muted small">Вход под root по ключу останется, чтобы Bastion Terminal продолжал работать как раньше. Запретить root можно потом в плейбуке «SSH — только по ключам».</p>
            </div>
          {/if}
          {#if s.id === 'ssh' && info?.code_after_key}
            <p class="muted small">На сервере включён вход с кодом из приложения — он останется.</p>
          {/if}
          {#if s.id === 'firewall' && s.on}
            <div class="opts">
              <label class="fld">Какие порты оставить открытыми, кроме SSH<input class="mono" bind:value={ports} placeholder="например 80/tcp,443/tcp для сайта" /></label>
              {#if !portsOk}<p class="bad small">Через запятую: 80/tcp,443/tcp</p>{/if}
              {#if openNow.length}<p class="muted small">Сейчас снаружи слушают: <span class="mono">{openNow.join(', ')}</span>. Если что-то из этого должно быть доступно из интернета, впишите порт.</p>{/if}
            </div>
          {/if}
        {/if}
        {#if s.note && (phase !== 'setup' || s.status === 'na' || s.status === 'already')}<p class="note">{s.note}</p>{/if}
        {#if s.status === 'fail' && error}
          {@const el = errLines(error)}
          <p class="bad small">{el?.msg ?? error}</p>
          {#if el?.raw}<p class="muted small mono">{el.raw}</p>{/if}
        {/if}
      </div>
    {/each}
  </div>

  {#if phase === 'finished'}
    <div class="card fin" class:part={skipped > 0}>
      <b>{skipped ? `Готово, но пропущено шагов: ${skipped}.` : 'Готово — базовая защита настроена.'}</b>
      {#if skipped}<p class="muted small">Пропущенные шаги можно сделать позже — по одному на вкладке «Плейбуки» или снова запустив этот мастер.</p>{/if}
      <p class="muted small">Дальше загляните в «Безопасность → Проверка»: Bastion Terminal пересчитает оценку и покажет, что ещё можно улучшить (например, вход с кодом из приложения или смену порта SSH).</p>
    </div>
  {/if}

  {#snippet footer()}
    {#if phase === 'setup'}
      <button class="btn" onclick={onclose}>Отмена</button>
      <button class="btn primary" disabled={!info || nothing || (steps[1].on && !userOk) || (steps[3].on && !portsOk) || server.state !== 'online'} onclick={() => go(0)}>
        <Rocket size={15} /> {nothing ? 'Всё уже сделано' : 'Начать'}
      </button>
    {:else if phase === 'running'}
      <span class="muted small grow">Не закрывайте окно — шаги идут по очереди…</span>
      <button class="btn primary" disabled><Loader2 size={14} class="spin" /> Работаю</button>
    {:else if phase === 'stopped'}
      <button class="btn ghost" onclick={() => { onclose(); openPlaybook(steps[current]?.playbook ?? ''); }} disabled={!steps[current]?.playbook}>Открыть плейбук</button>
      <button class="btn" onclick={skipFailed}>Пропустить шаг</button>
      <button class="btn primary" onclick={() => go(current)}>Повторить</button>
    {:else}
      <button class="btn primary" onclick={onclose}>Закрыть</button>
    {/if}
  {/snippet}
</Modal>

<style>
  .lead {
    margin: 0 0 14px;
    line-height: 1.5;
  }
  .steps {
    display: grid;
    gap: 8px;
  }
  .step {
    border: 1px solid var(--border);
    border-radius: var(--radius-s);
    padding: 10px 12px;
    background: var(--bg);
  }
  .step.off {
    opacity: 0.6;
  }
  .step.cur {
    border-color: var(--accent);
  }
  .step.fail {
    border-color: var(--rose);
  }
  .step.na {
    opacity: 0.6;
  }
  .shead {
    display: flex;
    gap: 9px;
    align-items: center;
  }
  .shead input[type='checkbox'] {
    margin: 0;
  }
  .st {
    display: inline-flex;
    color: var(--text-3);
  }
  .done .st,
  .already .st {
    color: var(--mint);
  }
  .fail .st {
    color: var(--rose);
  }
  .run .st,
  .confirm .st {
    color: var(--accent);
  }
  .sico {
    display: inline-flex;
    color: var(--accent);
  }
  .what {
    margin: 6px 0 0 26px;
    font-size: 12.5px;
    line-height: 1.5;
    color: var(--text-2, var(--text));
  }
  .note {
    margin: 6px 0 0 26px;
    font-size: 12.5px;
    color: var(--text-3);
  }
  .opts {
    margin: 8px 0 0 26px;
    display: grid;
    gap: 6px;
    font-size: 12.5px;
  }
  .opts label {
    display: flex;
    gap: 6px;
    align-items: center;
  }
  .opts label.dis {
    opacity: 0.55;
  }
  .fld {
    flex-direction: column;
    align-items: stretch !important;
  }
  .fld input,
  .opts select {
    width: 100%;
  }
  .small {
    font-size: 12px;
  }
  .bad.small,
  .muted.small.mono {
    margin: 6px 0 0 26px;
  }
  .fin {
    margin-top: 12px;
    border-color: var(--mint);
  }
  .fin.part {
    border-color: var(--amber);
  }
  .grow {
    flex: 1;
  }
</style>
