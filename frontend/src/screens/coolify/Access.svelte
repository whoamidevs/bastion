<script lang="ts">
  import { glide } from '../../lib/motion';
  // SSH keys Coolify uses for servers and repositories, and its GitHub and
  // GitLab connections.
  import { api } from '../../lib/events';
  import { cf, listOf, copyText } from '../../lib/coolify';
  import { toast, errText } from '../../lib/state.svelte';
  import Entities from './Entities.svelte';
  import { KeyRound, GitBranch, Copy, Sparkles } from 'lucide-svelte';

  let { server }: { server: string } = $props();
  let tab = $state<'keys' | 'github' | 'gitlab'>('keys');
  let keys = $state<[string, string][]>([]);
  let version = $state(0);
  let making = $state(false);
  let name = $state('');
  let busy = $state(false);
  let made = $state('');

  $effect(() => {
    void version;
    cf(server, 'GET', '/security/keys').then((r) => (keys = listOf(r).map((k) => [k.uuid, k.name]))).catch(() => (keys = []));
  });
  async function make() {
    busy = true;
    try {
      const k = await api.CoolifyNewKey(server, name);
      made = k.public;
      making = false;
      name = '';
      version++;
    } catch (e) {
      toast('error', errText(e), 10000);
    } finally {
      busy = false;
    }
  }
  const pem = (b: Record<string, any>) => (typeof b.private_key === 'string' ? { ...b, private_key: b.private_key.replace(/\r\n/g, '\n').trim() + '\n' } : b);
</script>

<nav class="cf-subnav" use:glide>
  <button class="cf-sub" class:active={tab === 'keys'} onclick={() => (tab = 'keys')}><KeyRound size={14} /> SSH-ключи</button>
  <button class="cf-sub" class:active={tab === 'github'} onclick={() => (tab = 'github')}><GitBranch size={14} /> GitHub</button>
  <button class="cf-sub" class:active={tab === 'gitlab'} onclick={() => (tab = 'gitlab')}><GitBranch size={14} /> GitLab</button>
</nav>
<div class="card">
  {#if tab === 'keys'}
    {#if making}
      <div class="cf-confirm calm"><span class="row" style="gap:8px"><input type="text" placeholder="Название ключа" bind:value={name} onkeydown={(e) => e.key === 'Enter' && name.trim() && make()} /><span class="muted">Закрытая часть сразу уйдёт в Coolify и нигде больше не сохранится.</span></span><button class="btn sm" onclick={() => (making = false)}>Отмена</button><button class="btn sm primary" onclick={make} disabled={busy || !name.trim()}>Создать</button></div>
    {/if}
    {#if made}
      <div class="cf-confirm calm"><span>Ключ создан. Добавьте эту строку на сервер в <span class="mono">~/.ssh/authorized_keys</span> или в репозиторий как ключ для деплоя:<code class="mono selectable pub">{made}</code></span><button class="btn sm" onclick={() => copyText(made)}><Copy size={13} /> скопировать</button><button class="btn sm ghost" onclick={() => (made = '')}>скрыть</button></div>
    {/if}
    <Entities {server} {version} path="/security/keys" about="Этими ключами Coolify заходит на серверы и в закрытые репозитории." addLabel="вставить свой" sub={(k) => k.fingerprint ?? k.description ?? ''} pill={(k) => (k.is_weak ? ['amber', 'слабый'] : null)}
      fields={(k) => [{ fields: [{ key: 'name', label: 'Название', required: true }, { key: 'description', label: 'Описание' }, ...(k ? [] : [{ key: 'private_key', label: 'Закрытый ключ', type: 'area' as const, rows: 8, required: true, placeholder: '-----BEGIN OPENSSH PRIVATE KEY-----', hint: 'Без пароля.' }])] }]}
      encode={pem}
      deleteText={(k) => `Удалить ключ «${k.name}»? Coolify откажет, если ключ ещё нужен серверу или приложению.`}
      extras={[{ label: 'открытая часть', icon: Copy, title: 'Скопировать строку для сервера или репозитория', show: (k) => !!k.public_key, run: async (k) => (await copyText(k.public_key), '') }]}>
      {#snippet tools()}<button class="btn sm primary" onclick={() => (making = !making)}><Sparkles size={13} /> создать ключ</button>{/snippet}
    </Entities>
  {:else if tab === 'github'}
    <Entities {server} path="/github-apps" id={(g) => String(g.id)} about="Подключение к закрытым репозиториям GitHub. Проще создать его кнопкой в панели Coolify, а здесь вписать данные уже готового GitHub App." addLabel="подключить GitHub App" sub={(g) => [g.html_url, g.organization].filter(Boolean).join(' · ')} canDelete={(g) => !g.is_public}
      pill={(g) => (g.is_public ? ['dim', 'открытые репозитории'] : g.installation_id ? ['mint', 'подключён'] : ['amber', 'не установлен'])}
      defaults={{ html_url: 'https://github.com', api_url: 'https://api.github.com' }}
      fields={(g) => [{ fields: [{ key: 'name', label: 'Название', required: true }, { key: 'organization', label: 'Организация' }, { key: 'html_url', label: 'Адрес GitHub', required: true }, { key: 'api_url', label: 'Адрес API' }, { key: 'app_id', label: 'App ID', type: 'number', required: !g }, { key: 'installation_id', label: 'Installation ID', type: 'number', required: !g }, { key: 'client_id', label: 'Client ID', required: !g }, { key: 'client_secret', label: 'Client secret', type: 'secret', required: !g }, { key: 'webhook_secret', label: 'Webhook secret', type: 'secret' }, ...(g ? [] : [{ key: 'private_key_uuid', label: 'Ключ GitHub App', type: 'select' as const, required: true, options: keys, hint: 'Сначала вставьте его на вкладке «SSH-ключи».' }])] }]}
      detailsLabel="репозитории">
      {#snippet details(g)}
        {#if g.is_public}<p class="muted">Это встроенное подключение: через него доступны любые открытые репозитории.</p>
        {:else}{#await cf(server, 'GET', `/github-apps/${g.id}/repositories`)}<div class="cf-spin"></div>{:then r}{#each listOf(r, 'repositories') as x}<div class="mono">{x.full_name ?? x.name}</div>{:else}<p class="muted">Репозиториев не видно: проверьте, к чему у GitHub App есть доступ.</p>{/each}{:catch e}<p class="bad selectable" style="white-space:pre-wrap">{errText(e)}</p>{/await}{/if}
      {/snippet}
    </Entities>
  {:else}
    <Entities {server} path="/gitlab-apps" id={(g) => String(g.id)} about="Подключение к GitLab: общему или своему." addLabel="подключить GitLab" sub={(g) => [g.html_url, g.group_name].filter(Boolean).join(' · ')} canDelete={(g) => !g.is_public}
      defaults={{ html_url: 'https://gitlab.com', api_url: 'https://gitlab.com/api/v4' }}
      fields={() => [{ fields: [{ key: 'name', label: 'Название', required: true }, { key: 'html_url', label: 'Адрес GitLab', required: true }, { key: 'api_url', label: 'Адрес API' }, { key: 'group_name', label: 'Группа' }, { key: 'client_id', label: 'Application ID' }, { key: 'client_secret', label: 'Secret', type: 'secret' }, { key: 'webhook_token', label: 'Токен вебхука', type: 'secret' }] }]} />
  {/if}
</div>

<style>
  .pub {
    display: block;
    margin-top: 6px;
    overflow-wrap: anywhere;
    font-size: 12px;
  }
</style>
