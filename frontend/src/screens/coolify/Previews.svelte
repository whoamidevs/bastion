<script lang="ts">
  import { cf, stateOf, stateClass, stateLabel } from '../../lib/coolify';
  import Entities from './Entities.svelte';
  import LogsView from './LogsView.svelte';
  import { Rocket } from 'lucide-svelte';

  // Only what was changed is sent, so an existing preview edits its address
  // and a new one is opened by the number of the pull request.
  let { server, base, compose = false }: { server: string; base: string; compose?: boolean } = $props();
  const path = $derived(`${base}/previews`);
</script>

<Entities
  {server}
  {path}
  about="Отдельная копия приложения для каждого pull request, со своим адресом."
  addLabel="открыть предпросмотр"
  empty="Предпросмотров нет."
  id={(p) => String(p.pull_request_id)}
  name={(p) => `Pull request №${p.pull_request_id}`}
  sub={(p) => p.domains ?? ''}
  pill={(p) => [stateClass(stateOf(p.status).state), stateLabel(p.status)]}
  fields={(p) => (p ? [{ fields: [{ key: 'domains', label: 'Адрес', wide: true }] }] : [{ fields: [{ key: 'pull_request_id', label: 'Номер pull request', type: 'number', required: true }, { key: 'pull_request_html_url', label: 'Ссылка на него', hint: 'Необязательно.' }] }])}
  canEdit={!compose}
  deleteText={(p) => `Удалить предпросмотр №${p.pull_request_id}? Его контейнеры будут остановлены.`}
  extras={[{ label: 'обновить', icon: Rocket, title: 'Собрать и запустить заново', run: async (p) => (await cf(server, 'POST', path, { pull_request_id: p.pull_request_id }), 'Деплой предпросмотра поставлен в очередь.') }]}
  detailsLabel="логи"
>
  {#snippet details(p)}
    <LogsView {server} sources={[{ label: '', path: `${path}/${p.pull_request_id}/logs` }]} />
  {/snippet}
</Entities>
