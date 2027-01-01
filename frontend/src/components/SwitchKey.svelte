<script lang="ts">
  // «Сменить ключ входа»: a new (or another existing) key goes onto the server,
  // a separate login proves it works, the profile switches, the old key goes.
  import type { desktop } from '../../wailsjs/go/models';
  import { EventsOn } from '../../wailsjs/runtime/runtime';
  import { toast, errText } from '../lib/state.svelte';
  import { api } from '../lib/events';
  import { errLines } from '../lib/format';
  import Modal from './Modal.svelte';
  import { onDestroy } from 'svelte';
  import { CheckCircle2, XCircle, Circle, Loader2, MinusCircle } from 'lucide-svelte';

  let { server, keys, onclose }: { server: desktop.ServerView; keys: desktop.LocalKey[]; onclose: (changed: boolean) => void } = $props();

  const slug = (s: string) => s.toLowerCase().replace(/[^a-z0-9]+/g, '_').replace(/^_+|_+$/g, '').slice(0, 24) || 'server';
  const d = new Date();
  const stamp = `${d.getFullYear()}${String(d.getMonth() + 1).padStart(2, '0')}${String(d.getDate()).padStart(2, '0')}`;
  const files = $derived(keys.filter((k) => k.path));
  const current = $derived(files.find((k) => k.uses.some((u) => u.server_id === server.ID && u.profile)));

  let mode = $state<'new' | 'existing'>('new');
  let name = $state(`bastion_${slug(server.Name)}_${stamp}`);
  let pass = $state('');
  let existing = $state('');
  let removeOld = $state(!!server.KeyFile);
  let running = $state(false);
  let done = $state(false);
  let steps = $state<desktop.RotateStep[]>([]);
  let error = $state('');

  $effect(() => {
    if (!existing && files.length) existing = (files.find((k) => k.fp !== current?.fp) ?? files[0]).path ?? '';
  });

  const off = EventsOn('keys:step', (ev: { server_id: string; step: desktop.RotateStep }) => {
    if (ev.server_id !== server.ID) return;
    const i = steps.findIndex((s) => s.id === ev.step.id);
    if (i >= 0) steps[i] = ev.step;
    else steps.push(ev.step);
  });
  onDestroy(off);

  const nameOk = $derived(/^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/.test(name.trim()));
  const sameKey = $derived(mode === 'existing' && !!current && files.find((k) => k.path === existing)?.fp === current.fp);

  async function run() {
    running = true;
    error = '';
    steps = [
      { id: 'add', title: 'Добавить новый ключ на сервер', status: 'wait' },
      { id: 'prove', title: 'Войти новым ключом отдельным подключением', status: 'wait' },
      { id: 'profile', title: 'Переключить Bastion Terminal на новый ключ', status: 'wait' },
      { id: 'remove', title: 'Убрать старый ключ с сервера', status: 'wait' },
    ] as desktop.RotateStep[];
    try {
      let path = existing;
      if (mode === 'new') {
        const k = await api.GenerateKey(name.trim(), '', pass);
        path = k.path ?? '';
      }
      const r = await api.SwitchKey(server.ID, path, removeOld);
      steps = r.steps;
      if (r.error) error = r.error;
      else {
        done = true;
        toast('ok', 'Ключ сменён: Bastion Terminal входит новым ключом', 7000);
      }
    } catch (e) {
      error = errText(e);
    } finally {
      running = false;
    }
  }
  const icon: Record<string, any> = { ok: CheckCircle2, fail: XCircle, skip: MinusCircle, run: Loader2, wait: Circle };
</script>

<Modal title="Сменить ключ входа — {server.Name}" width={600} onclose={running ? undefined : () => onclose(done)}>
  {#if steps.length === 0}
    <p>Bastion Terminal заменит ключ, которым входит на сервер, так, чтобы вы ни на секунду не остались без доступа:</p>
    <ol class="plan">
      <li><b>Добавит новый ключ</b> на сервер. Старый пока остаётся.</li>
      <li><b>Войдёт отдельным подключением</b>, используя только новый ключ. Не получилось — новый ключ убирается, и всё остаётся как было.</li>
      <li><b>Переключит профиль сервера</b> в Bastion Terminal на новый ключ.</li>
      <li><b>Уберёт старый ключ</b> с сервера, если вы этого хотите. Тогда старым файлом больше никто не войдёт.</li>
    </ol>
    <div class="choice">
      <label class="opt"><input type="radio" bind:group={mode} value="new" /> <span><b>Создать новый ключ</b><span class="muted small">Ed25519 в папке ~/.ssh — так надёжнее всего</span></span></label>
      {#if mode === 'new'}
        <div class="sub">
          <label class="fld">Имя файла<input class="mono" bind:value={name} /></label>
          <label class="fld"><span>Пароль на ключ <span class="muted">(необязательно)</span></span><input type="password" bind:value={pass} autocomplete="new-password" /></label>
          {#if !nameOk}<p class="bad small">Латинские буквы, цифры, точка, дефис, подчёркивание</p>{/if}
        </div>
      {/if}
      <label class="opt" class:dis={!files.length}><input type="radio" bind:group={mode} value="existing" disabled={!files.length} /> <span><b>Взять ключ, который уже есть</b><span class="muted small">{files.length ? 'из файлов на этом компьютере' : 'файлов ключей пока нет'}</span></span></label>
      {#if mode === 'existing'}
        <div class="sub">
          <select bind:value={existing}>
            {#each files as k}<option value={k.path}>{k.name} · {k.type}{k.fp === current?.fp ? ' (сейчас)' : ''}</option>{/each}
          </select>
          {#if sameKey}<p class="warn small">Это тот же ключ, которым Bastion Terminal входит сейчас.</p>{/if}
        </div>
      {/if}
    </div>
    <label class="opt chk" class:dis={!server.KeyFile}>
      <input type="checkbox" bind:checked={removeOld} disabled={!server.KeyFile} />
      <span>
        <b>Убрать старый ключ с сервера</b>
        <span class="muted small">{server.KeyFile ? `Старый ключ ${server.KeyFile.split(/[\\/]/).pop()} перестанет работать на этом сервере. Сам файл на компьютере останется.` : 'Сейчас Bastion Terminal входит не по файлу ключа — убирать нечего.'}</span>
      </span>
    </label>
  {:else}
    <div class="steps">
      {#each steps as s (s.id)}
        {@const I = icon[s.status] ?? Circle}
        <div class="step {s.status}">
          <span class="si"><I size={16} class={s.status === 'run' ? 'spin' : ''} /></span>
          <div>
            <b>{s.title}</b>
            {#if s.text}<div class="muted small">{errLines(s.text)?.msg ?? s.text}</div>{/if}
          </div>
        </div>
      {/each}
    </div>
    {#if error}
      {@const el = errLines(error)}
      <p class="bad" style="margin-top:12px">{el?.msg ?? error}</p>
      {#if el?.raw}<p class="muted small mono">{el.raw}</p>{/if}
    {/if}
    {#if done}<p class="ok" style="margin-top:12px">Готово. Bastion Terminal входит на {server.Name} новым ключом.</p>{/if}
  {/if}
  {#snippet footer()}
    {#if steps.length === 0}
      <button class="btn" onclick={() => onclose(false)}>Отмена</button>
      <button class="btn primary" disabled={(mode === 'new' && !nameOk) || (mode === 'existing' && (!existing || sameKey))} onclick={run}>Сменить ключ</button>
    {:else}
      <button class="btn primary" disabled={running} onclick={() => onclose(done)}>{running ? 'Идёт смена ключа…' : 'Закрыть'}</button>
    {/if}
  {/snippet}
</Modal>

<style>
  .plan {
    margin: 10px 0 14px 18px;
    padding: 0;
    display: grid;
    gap: 6px;
    line-height: 1.45;
  }
  .choice {
    display: grid;
    gap: 8px;
    margin-bottom: 12px;
  }
  .opt {
    display: flex;
    gap: 10px;
    align-items: flex-start;
    cursor: pointer;
  }
  .opt > span {
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .opt.dis {
    opacity: 0.55;
    cursor: default;
  }
  .opt input {
    margin-top: 3px;
  }
  .sub {
    margin: 0 0 4px 26px;
  }
  .sub select {
    width: 100%;
  }
  .fld {
    display: flex;
    flex-direction: column;
    gap: 4px;
    margin-top: 8px;
    font-size: 12.5px;
  }
  .fld input {
    width: 100%;
  }
  .chk {
    border-top: 1px solid var(--border);
    padding-top: 12px;
  }
  .small {
    font-size: 12px;
  }
  .steps {
    display: grid;
    gap: 10px;
  }
  .step {
    display: flex;
    gap: 10px;
    align-items: flex-start;
  }
  .si {
    flex: none;
    display: inline-flex;
    margin-top: 1px;
    color: var(--text-3);
  }
  .step.ok .si {
    color: var(--mint);
  }
  .step.fail .si {
    color: var(--rose);
  }
  .step.run .si {
    color: var(--accent);
  }
  .step.wait,
  .step.skip {
    opacity: 0.7;
  }
</style>
