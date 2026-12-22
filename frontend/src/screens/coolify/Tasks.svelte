<script lang="ts">
  import { cf, listOf, when } from '../../lib/coolify';
  import { errText } from '../../lib/state.svelte';
  import Entities, { type Item } from './Entities.svelte';
  import { freqLabel, type Group } from './Fields.svelte';
  import { Play } from 'lucide-svelte';

  // containers: names to choose from when there is more than one.
  let { server, base, containers = [] }: { server: string; base: string; containers?: string[] } = $props();
  const path = $derived(`${base}/scheduled-tasks`);
  const fields = (): Group[] => [
    {
      fields: [
        { key: 'name', label: 'Название', required: true },
        { key: 'frequency', label: 'Как часто', type: 'freq', required: true },
        { key: 'command', label: 'Команда', type: 'area', rows: 2, required: true, placeholder: 'php artisan schedule:run', hint: 'Выполняется внутри контейнера.' },
        containers.length ? { key: 'container', label: 'В каком контейнере', type: 'select', options: [['', 'не выбран'], ...containers.map((c) => [c, c] as [string, string])] } : { key: 'container', label: 'Контейнер', hint: 'Нужно, только если их несколько.' },
        { key: 'timeout', label: 'Предельное время, секунд', type: 'number' },
        { key: 'enabled', label: 'Включена', type: 'bool' },
      ],
    },
  ];
  const runLabel = (s?: string) => (s === 'success' ? 'готово' : s === 'failed' ? 'ошибка' : 'идёт');
</script>

<Entities
  {server}
  {path}
  about="Команды, которые Coolify сам запускает внутри контейнера по расписанию."
  addLabel="задача"
  empty="Задач по расписанию нет."
  {fields}
  defaults={{ frequency: 'daily', enabled: true, timeout: 300 }}
  sub={(t) => `${freqLabel(t.frequency)} · ${t.command}${t.container ? ` · ${t.container}` : ''}`}
  pill={(t) => (t.disabled_reason ? ['rose', 'отключена после ошибок'] : t.enabled ? ['mint', 'включена'] : ['dim', 'выключена'])}
  deleteText={(t) => `Удалить задачу «${t.name}»?`}
  extras={[{ label: 'запустить', icon: Play, run: async (t) => (await cf(server, 'POST', `${path}/${t.uuid}/execute`), `Задача «${t.name}» запущена. Итог появится в «запусках».`) }]}
  detailsLabel="запуски"
>
  {#snippet details(t: Item)}
    {#await cf(server, 'GET', `${path}/${t.uuid}/executions`)}
      <div class="cf-spin"></div>
    {:then r}
      {@const runs = listOf(r, 'executions')}
      {#if runs.length === 0}<p class="muted">Эта задача ещё не запускалась.</p>{/if}
      {#each runs.slice(0, 20) as x (x.uuid)}
        <div class="run"><span class="cf-nowrap">{when(x.started_at ?? x.created_at)}</span><span class="pill {x.status === 'success' ? 'mint' : x.status === 'failed' ? 'rose' : 'sky'}">{runLabel(x.status)}</span><pre class="selectable">{x.message ?? ''}</pre></div>
      {/each}
    {:catch e}<p class="bad selectable">{errText(e)}</p>{/await}
  {/snippet}
</Entities>

<style>
  .run {
    display: grid;
    grid-template-columns: auto auto minmax(0, 1fr);
    align-items: start;
    gap: 10px;
    padding: 4px 0;
    font-size: 12px;
  }
  pre {
    margin: 0;
    max-height: 160px;
    overflow: auto;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
</style>
