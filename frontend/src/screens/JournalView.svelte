<script lang="ts">
  import type { desktop, journal } from '../../wailsjs/go/models';
  import { api } from '../lib/events';
  import { time, eventLabel } from '../lib/format';

  let { server }: { server: desktop.ServerView } = $props();
  let entries = $state<journal.Entry[]>([]);
  $effect(() => {
    void api.Journal(server.ID, 300).then((e) => (entries = e ?? []));
  });
  function glyph(ev: string): { g: string; c: string } {
    switch (ev) {
      case 'apply':
      case 'confirm':
        return { g: '✔', c: 'ok' };
      case 'rollback':
      case 'fail':
        return { g: '✖', c: 'bad' };
      case 'plan':
        return { g: '◐', c: 'accent' };
      case 'hostkey':
        return { g: '⚿', c: 'warn' };
      case 'connect':
        return { g: '⇄', c: 'muted' };
      default:
        return { g: '·', c: 'dim' };
    }
  }
</script>

<div class="card fade-in">
  <h3>Что происходило с {server.Name}</h3>
  {#if entries.length === 0}
    <p class="muted">Пока пусто. Здесь будут подключения, запомненные ключи сервера, проверки планов и применённые плейбуки.</p>
  {:else}
    <table class="table compact selectable">
      <tbody>
        {#each entries as e}
          {@const g = glyph(e.event)}
          <tr>
            <td class="muted mono nowrap">{time(e.time, true)}</td>
            <td class={g.c}>{g.g}</td>
            <td class="nowrap"><b>{eventLabel(e.event)}</b></td>
            <td class="accent mono">{e.playbook ?? ''}</td>
            <td class="muted">{e.detail ?? ''}{#if e.run_id}<span class="dim mono"> · {e.run_id}</span>{/if}</td>
          </tr>
        {/each}
      </tbody>
    </table>
  {/if}
</div>

<style>
  .nowrap {
    white-space: nowrap;
  }
</style>
