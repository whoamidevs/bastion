<script lang="ts">
  import type { desktop } from '../../wailsjs/go/models';
  import { Terminal as XTerm } from '@xterm/xterm';
  import { FitAddon } from '@xterm/addon-fit';
  import { EventsOn } from '../../wailsjs/runtime/runtime';
  import { api } from '../lib/events';
  import { app, toast, errText } from '../lib/state.svelte';
  import { b64decode, b64encode } from '../lib/format';
  import Waiting from '../components/Waiting.svelte';
  import { onDestroy } from 'svelte';

  let { server }: { server: desktop.ServerView } = $props();
  let host = $state<HTMLDivElement | null>(null);
  let shellID = $state('');
  let exited = $state('');
  let term: XTerm | null = null;
  let fit: FitAddon | null = null;
  let offData: (() => void) | null = null;
  let offExit: (() => void) | null = null;
  let ro: ResizeObserver | null = null;

  const theme = $derived(app.theme);

  function palette(dark: boolean) {
    return dark
      ? { background: '#0e1016', foreground: '#e6e9ef', cursor: '#5eead4', selectionBackground: 'rgba(94,234,212,0.25)', black: '#1d2230', brightBlack: '#4c5366', red: '#fb7185', green: '#4ade80', yellow: '#fbbf24', blue: '#7dd3fc', magenta: '#c4b5fd', cyan: '#5eead4', white: '#e6e9ef' }
      : { background: '#ffffff', foreground: '#171b26', cursor: '#0d9488', selectionBackground: 'rgba(13,148,136,0.2)', black: '#171b26', brightBlack: '#6b7387', red: '#be123c', green: '#15803d', yellow: '#b45309', blue: '#0369a1', magenta: '#6d4fd6', cyan: '#0f9b8e', white: '#f4f5f8' };
  }

  async function open() {
    if (!host || server.state !== 'online' || term) return;
    term = new XTerm({ fontFamily: 'JetBrains Mono Variable, Menlo, monospace', fontSize: 13, lineHeight: 1.2, cursorBlink: true, theme: palette(theme === 'dark'), allowProposedApi: true, scrollback: 5000 });
    fit = new FitAddon();
    term.loadAddon(fit);
    term.open(host);
    fit.fit();
    try {
      shellID = await api.OpenShell(server.ID, term.cols, term.rows);
    } catch (e) {
      toast('error', errText(e));
      return;
    }
    const id = shellID;
    offData = EventsOn(`shell:data:${id}`, (b64: string) => term?.write(b64decode(b64)));
    offExit = EventsOn(`shell:exit:${id}`, (msg: string) => {
      exited = msg || 'сеанс завершён';
      term?.write(`\r\n\x1b[2m[${exited}]\x1b[0m\r\n`);
    });
    term.onData((d) => void api.ShellInput(id, b64encode(d)));
    term.onResize(({ cols, rows }) => void api.ShellResize(id, cols, rows));
    ro = new ResizeObserver(() => fit?.fit());
    ro.observe(host);
    term.focus();
  }

  $effect(() => {
    if (server.state === 'online' && host) void open();
  });
  $effect(() => {
    if (term) term.options.theme = palette(theme === 'dark');
  });

  function reopen() {
    cleanup();
    exited = '';
    void open();
  }

  function cleanup() {
    offData?.();
    offExit?.();
    ro?.disconnect();
    if (shellID) void api.CloseShell(shellID);
    term?.dispose();
    term = null;
    fit = null;
    shellID = '';
  }
  onDestroy(cleanup);
</script>

{#if server.state !== 'online'}
  <div style="padding:18px 22px"><Waiting {server} text="Терминал откроется, когда сервер будет подключён." /></div>
{:else}
  <div class="termwrap">
    <div class="bar">
      <span class="muted small">Терминал {server.uses_tor ? 'через Tor' : server.route_kind === 'direct' ? 'напрямую' : 'через ' + server.route_string} · {server.User}@{server.Host}</span>
      {#if exited}<button class="btn sm" onclick={reopen}>Открыть заново</button>{/if}
    </div>
    <div class="term" bind:this={host}></div>
  </div>
{/if}

<style>
  .termwrap {
    display: flex;
    flex-direction: column;
    height: 100%;
    background: var(--bg);
  }
  .bar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 6px 16px;
    border-bottom: 1px solid var(--border);
  }
  .term {
    flex: 1;
    min-height: 0;
    padding: 8px 10px;
  }
  .term :global(.xterm) {
    height: 100%;
  }
  .small {
    font-size: 12px;
  }
</style>
