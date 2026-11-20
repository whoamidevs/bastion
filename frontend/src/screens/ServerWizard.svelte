<script lang="ts">
  import Modal from '../components/Modal.svelte';
  import { app, toast, errText, openServer } from '../lib/state.svelte';
  import { api, refreshServers } from '../lib/events';
  import { inventory, type desktop } from '../../wailsjs/go/models';
  import Badge from '../components/Badge.svelte';
  import { torFirst } from '../lib/format';

  let { edit, onclose }: { edit?: inventory.Server; onclose: () => void } = $props();

  let name = $state(edit?.Name ?? '');
  let host = $state(edit?.Host ?? '');
  let port = $state(edit?.Port ?? 22);
  let user = $state(edit?.User ?? 'root');
  let auth = $state<'agent' | 'key' | 'password' | 'key+password'>(
    edit?.KeyFile && edit?.AskPassword ? 'key+password' : edit?.KeyFile ? 'key' : edit?.AskPassword ? 'password' : 'agent'
  );
  let keyFile = $state(edit?.KeyFile ?? '');
  let route = $state(edit?.Route || (app.info?.settings?.TorOnly ? 'tor' : 'direct'));
  const torOnly = $derived(!!app.info?.settings?.TorOnly);
  let group = $state(edit?.Group ?? '');
  let tags = $state((edit?.Tags ?? []).join(', '));
  let notes = $state(edit?.Notes ?? '');

  let testing = $state(false);
  let steps = $state<desktop.DiagnoseStep[]>([]);
  let error = $state('');

  const routes = $derived(app.info?.routes ?? []);
  const routeObj = $derived(routes.find((r) => r.Name === route));
  const routeKind = $derived.by(() => {
    const hops = routeObj?.Hops ?? [];
    if (hops.length === 0) return 'direct';
    if (hops.length > 1) return 'chain';
    const k = hops[0].Kind;
    return k === 'direct' ? 'direct' : k === 'tor' ? 'tor' : k === 'jump' ? 'jump' : 'proxy';
  });

  function build(): inventory.Server {
    const sv = inventory.Server.createFrom({
      ...(edit ?? {}),
      ID: edit?.ID ?? '',
      Name: name.trim() || host.trim(),
      Host: host.trim(),
      Port: Number(port) || 22,
      User: user.trim(),
      Route: route === 'direct' ? '' : route,
      Group: group.trim(),
      Tags: tags.split(',').map((t) => t.trim()).filter(Boolean),
      Notes: notes.trim(),
      KeyFile: auth === 'key' || auth === 'key+password' ? keyFile.trim() : '',
      UseAgent: auth === 'agent',
      AskPassword: auth === 'password' || auth === 'key+password',
    });
    return sv;
  }

  function validate(): string {
    if (!host.trim()) return 'Укажите хост';
    if (!user.trim()) return 'Укажите пользователя';
    if ((auth === 'key' || auth === 'key+password') && !keyFile.trim()) return 'Укажите файл ключа';
    if (torOnly && !torFirst(routeObj?.Hops)) return 'Включён режим «Только через Tor»: выберите маршрут, который начинается с Tor';
    if (host.trim().toLowerCase().endsWith('.onion') && !(routeObj?.Hops ?? []).some((h) => h.Kind === 'tor')) return '.onion-адрес требует маршрут через Tor';
    return '';
  }

  async function test() {
    error = validate();
    if (error) return;
    testing = true;
    steps = [];
    try {
      steps = (await api.DiagnoseView(build())) ?? [];
    } catch (e) {
      error = errText(e);
    } finally {
      testing = false;
    }
  }

  async function save() {
    error = validate();
    if (error) return;
    try {
      const saved = await api.SaveServer(build());
      await refreshServers();
      openServer(saved.ID);
      toast('ok', `Сохранено: ${saved.Name}`);
      onclose();
    } catch (e) {
      error = errText(e);
    }
  }
</script>

<Modal title={edit ? 'Изменить сервер' : 'Новый сервер'} {onclose} width={680}>
  <div class="form">
    <div class="two">
      <label><span>Имя</span><input bind:value={name} placeholder="prod-web-1" /></label>
      <label><span>Группа</span><input bind:value={group} placeholder="prod" /></label>
    </div>
    <div class="three">
      <label class="wide"><span>Хост или .onion</span><input class="mono" bind:value={host} placeholder="203.0.113.10 или xyz.onion" /></label>
      <label><span>Порт</span><input class="mono" type="number" bind:value={port} /></label>
      <label><span>Пользователь</span><input class="mono" bind:value={user} /></label>
    </div>
    <div class="two">
      <label>
        <span>Как входить</span>
        <select bind:value={auth}>
          <option value="agent">ключом из ssh-agent</option>
          <option value="key">файлом ключа</option>
          <option value="password">по паролю или коду (при входе можно запомнить)</option>
          <option value="key+password">ключом, а если не подойдёт — по паролю</option>
        </select>
      </label>
      <label>
        <span>Маршрут <Badge route={routeKind} /></span>
        <select bind:value={route}>
          {#each routes as r}<option value={r.Name} disabled={torOnly && !torFirst(r.Hops)}>{r.Name === 'direct' ? 'напрямую' : r.Name === 'tor' ? 'через Tor' : r.Name + ' — ' + (r.Hops ?? []).map((h) => h.Kind).join(' → ')}{torOnly && !torFirst(r.Hops) ? ' (мимо Tor — запрещено)' : ''}</option>{/each}
        </select>
      </label>
    </div>
    {#if auth === 'key' || auth === 'key+password'}
      <label><span>Файл ключа (приватный)</span><input class="mono" bind:value={keyFile} placeholder="~/.ssh/id_ed25519" /></label>
    {/if}
    <div class="two">
      <label><span>Теги</span><input bind:value={tags} placeholder="web, ubuntu" /></label>
      <label><span>Заметки</span><input bind:value={notes} /></label>
    </div>

    {#if error}<p class="bad">✖ {error}</p>{/if}

    {#if testing || steps.length}
      <div class="diag">
        <div class="row"><b>Диагностика маршрута</b>{#if testing}<span class="muted pulse">выполняется… при первом подключении появится вопрос про отпечаток</span>{/if}</div>
        {#each steps as s}
          <div class="step">
            <span class={s.skipped ? 'dim' : s.ok ? 'ok' : 'bad'}>{s.skipped ? '↷' : s.ok ? '✔' : '✖'}</span>
            <span class="grow">{s.name}</span>
            <span class="muted mono">{s.took_ms} ms</span>
          </div>
          {#if s.error}<div class="detail bad">{s.error}</div>{/if}
          {#if s.detail}<div class="detail muted">{s.detail}</div>{/if}
        {/each}
      </div>
    {/if}
  </div>
  {#snippet footer()}
    <button class="btn" onclick={test} disabled={testing}>{testing ? 'Проверяю…' : 'Проверить соединение'}</button>
    <button class="btn primary" onclick={save}>Сохранить</button>
  {/snippet}
</Modal>

<style>
  .form {
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
  .two {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 12px;
  }
  .three {
    display: grid;
    grid-template-columns: 2fr 90px 1fr;
    gap: 12px;
  }
  label {
    display: flex;
    flex-direction: column;
    gap: 5px;
    font-size: 12px;
    color: var(--text-3);
  }
  label > span {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  input,
  select {
    width: 100%;
  }
  .diag {
    border: 1px solid var(--border);
    border-radius: var(--radius-s);
    padding: 10px 12px;
    background: var(--bg-2);
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .step {
    display: flex;
    gap: 10px;
    align-items: center;
    font-size: 13px;
  }
  .detail {
    font-size: 12px;
    padding-left: 22px;
    white-space: pre-wrap;
  }
</style>
