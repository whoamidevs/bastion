<script lang="ts">
  import type { desktop } from '../../../wailsjs/go/models';
  import { toast, errText, openKeys } from '../../lib/state.svelte';
  import { api } from '../../lib/events';
  import { createLoader } from '../../lib/load.svelte';
  import { when } from '../../lib/format';
  import Waiting from '../../components/Waiting.svelte';
  import SecHead from '../../components/SecHead.svelte';
  import Modal from '../../components/Modal.svelte';
  import { Trash2, KeyRound } from 'lucide-svelte';

  let { server }: { server: desktop.ServerView } = $props();
  const L = createLoader(() => api.Users(server.ID));
  let confirmKey = $state<desktop.AuthKey | null>(null);
  let removing = $state(false);
  $effect(() => {
    if (server.state === 'online' && !L.st.data && !L.st.busy) void L.load();
  });
  const v = $derived(L.st.data);

  function sshdLine(k: string, val?: string): string {
    switch (k) {
      case 'permitrootlogin':
        return { yes: 'root может входить как угодно', no: 'root не может входить по SSH', 'prohibit-password': 'root входит только по ключу', 'without-password': 'root входит только по ключу', 'forced-commands-only': 'root — только заданные команды' }[val ?? ''] ?? val ?? '';
      case 'passwordauthentication':
        return val === 'no' ? 'вход по паролю выключен' : 'вход по паролю включён';
    }
    return '';
  }
  function pw(p: string): string {
    return { set: 'пароль задан', empty: 'пароль пустой', locked: 'пароль отключён', unknown: 'пароль: нет данных' }[p] ?? p;
  }
  async function remove() {
    if (!confirmKey) return;
    removing = true;
    try {
      await api.RemoveKey(server.ID, confirmKey.user, confirmKey.file, confirmKey.fp);
      toast('ok', `Ключ «${confirmKey.comment || confirmKey.fp}» удалён у ${confirmKey.user}`);
      confirmKey = null;
      await L.load();
    } catch (e) {
      toast('error', errText(e), 9000);
    } finally {
      removing = false;
    }
  }
</script>

{#if server.state !== 'online'}
  <Waiting {server} text="Учётные записи и ключи читаются с подключённого сервера." />
{:else}
  <div class="fade-in">
    <SecHead title="Пользователи и ключи" sub="Кто может войти на сервер, у кого права администратора и чьи ключи открывают дверь. Ключ без подписи или с незнакомой подписью — повод проверить, откуда он взялся." busy={L.st.busy} at={v?.at as any} onrefresh={L.load}>
      <button class="btn sm" onclick={() => openKeys(server.ID)} title="Новый ключ на сервер, проверка входа, затем удаление старого"><KeyRound size={13} /> Сменить ключ входа</button>
    </SecHead>
    {#if L.st.error}<p class="bad">{L.st.error}</p>{/if}
    {#if v}
      <div class="card summary">
        <span>{#if v.problems}<b class="bad">Найдено проблем: {v.problems}</b>{:else}<b class="ok">✔ Явных проблем нет</b>{/if}</span>
        {#if v.sshd.permitrootlogin}<span class="muted">· {sshdLine('permitrootlogin', v.sshd.permitrootlogin)}</span>{/if}
        {#if v.sshd.passwordauthentication}<span class="muted">· {sshdLine('passwordauthentication', v.sshd.passwordauthentication)}</span>{/if}
        {#if v.sshd.authenticationmethods && v.sshd.authenticationmethods !== 'any'}<span class="muted">· вход в два шага: <span class="mono">{v.sshd.authenticationmethods}</span></span>{/if}
      </div>
      {#each v.users as u}
        <div class="card user" class:bad-card={u.bad}>
          <div class="uh">
            <h3>{u.name}</h3>
            <span class="muted mono small">uid {u.uid} · {u.home} · {u.shell}</span>
            {#if u.uid === 0}<span class="pill rose">полные права (root)</span>{:else if u.sudo}<span class="pill amber">администратор (sudo){u.nopasswd ? ', без пароля' : ''}</span>{/if}
            {#if u.system}<span class="pill dim">служебная</span>{/if}
          </div>
          <div class="facts">
            <span>Вход по SSH: {#if u.can_ssh}<b>{u.ssh_how}</b>{:else}<span class="muted">нет — {u.ssh_how}</span>{/if}</span>
            <span class="muted">· {pw(u.password)}</span>
            {#if u.last_login}<span class="muted">· последний вход: {u.last_login}</span>{/if}
          </div>
          {#if u.flags.length}
            <ul class="flags">{#each u.flags as f}<li class="bad">{f}</li>{/each}</ul>
          {/if}
          {#if u.keys.length}
            <table class="table compact keys">
              <thead><tr><th>Ключ</th><th>Подпись</th><th>Отпечаток</th><th>Последний вход</th><th></th></tr></thead>
              <tbody>
                {#each u.keys as k}
                  <tr>
                    <td class="nowrap"><KeyRound size={12} /> {k.type.replace('ssh-', '')}{#if k.bits}&nbsp;{k.bits}{/if}{#if k.weak}<div class="bad small">{k.weak}</div>{/if}</td>
                    <td>{k.comment || '—'}{#if k.bastion}<span class="pill mint" style="margin-left:6px">этим ключом входит Bastion</span>{:else if k.local}<span class="pill sky" style="margin-left:6px" title={k.local}>ключ с этого компьютера</span>{/if}{#if k.options}<div class="muted mono small">{k.options}</div>{/if}</td>
                    <td class="mono muted small" title={k.fp}>{k.fp ? k.fp.slice(7, 23) + '…' : ''}</td>
                    <td class="muted nowrap">{k.last_use ? when(k.last_use as any) : 'за 90 дней не использовался'}</td>
                    <td style="text-align:right">
                      {#if k.fp}
                        <button class="btn sm ghost" disabled={k.bastion} title={k.bastion ? 'Bastion входит этим ключом — удалив его, вы потеряете доступ' : 'Удалить ключ с сервера'} onclick={() => (confirmKey = k)}><Trash2 size={13} /></button>
                      {/if}
                    </td>
                  </tr>
                {/each}
              </tbody>
            </table>
          {/if}
        </div>
      {/each}
      {#if v.hidden}<p class="muted small">Скрыто служебных учётных записей, в которые нельзя войти: {v.hidden}.</p>{/if}
    {:else if L.st.busy}
      <div class="empty"><div class="pulse muted">Читаю учётные записи…</div></div>
    {/if}
  </div>
{/if}

{#if confirmKey}
  <Modal title="Удалить ключ?" danger onclose={() => (confirmKey = null)}>
    <p>Пользователь <b>{confirmKey.user}</b> больше не сможет входить ключом <b>«{confirmKey.comment || 'без подписи'}»</b>.</p>
    <p class="mono muted small" style="margin-top:8px">{confirmKey.fp}<br />{confirmKey.file}, строка {confirmKey.line}</p>
    <p class="muted small" style="margin-top:8px">Рядом с файлом останется копия с датой в имени — ключ можно будет вернуть.</p>
    {#snippet footer()}
      <button class="btn" onclick={() => (confirmKey = null)}>Отмена</button>
      <button class="btn danger" onclick={remove} disabled={removing}>Удалить ключ</button>
    {/snippet}
  </Modal>
{/if}

<style>
  .small {
    font-size: 12px;
  }
  .nowrap {
    white-space: nowrap;
  }
  .summary {
    display: flex;
    gap: 8px;
    flex-wrap: wrap;
    align-items: baseline;
  }
  .uh {
    display: flex;
    gap: 10px;
    align-items: baseline;
    flex-wrap: wrap;
  }
  .uh h3 {
    margin: 0;
    font-size: 15px;
    text-transform: none;
    letter-spacing: 0;
    color: var(--text);
  }
  .facts {
    margin-top: 6px;
    display: flex;
    gap: 6px;
    flex-wrap: wrap;
    font-size: 12.5px;
  }
  .flags {
    margin: 8px 0 0;
    padding-left: 18px;
    font-size: 12.5px;
  }
  .keys {
    margin-top: 10px;
  }
  .bad-card {
    border-color: var(--rose);
  }
</style>
