<script lang="ts">
  import { routeClass, routeLabel } from '../lib/format';
  let { route, state }: { route?: string; state?: string } = $props();
</script>

{#if route !== undefined}
  <span class="pill {routeClass(route)}" title={routeLabel(route)}>
    {#if route === 'tor' || route === 'chain'}◉{:else if route === 'jump'}↷{:else if route === 'proxy'}⇄{:else}→{/if}
    <span class="lbl">{routeLabel(route)}</span>
  </span>
{/if}
{#if state !== undefined}
  {#if state === 'online'}
    <span class="pill mint"><span class="dot"></span>в сети</span>
  {:else if state === 'connecting'}
    <span class="pill amber"><span class="dot pulse"></span>подключаюсь</span>
  {:else if state === 'error'}
    <span class="pill rose"><span class="dot"></span>ошибка</span>
  {:else if state === 'offline'}
    <span class="pill rose"><span class="dot"></span>связь потеряна</span>
  {:else}
    <span class="pill dim"><span class="dot"></span>не подключён</span>
  {/if}
{/if}

<style>
  .dot {
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: currentColor;
    display: inline-block;
  }
</style>
