<script lang="ts">
  import { untrack } from 'svelte';
  import Sidebar from './components/Sidebar.svelte';
  import TopBar from './components/TopBar.svelte';
  import PromptModal from './components/PromptModal.svelte';
  import Toasts from './components/Toasts.svelte';
  import CommandPalette from './components/CommandPalette.svelte';
  import Welcome from './screens/Welcome.svelte';
  import Setup from './screens/Setup.svelte';
  import Settings from './screens/Settings.svelte';
  import ServerWizard from './screens/ServerWizard.svelte';
  import Overview from './screens/Overview.svelte';
  import Stats from './screens/Stats.svelte';
  import Security from './screens/Security.svelte';
  import Services from './screens/Services.svelte';
  import Docker from './screens/Docker.svelte';
  import Coolify from './screens/Coolify.svelte';
  import Logs from './screens/Logs.svelte';
  import Playbooks from './screens/Playbooks.svelte';
  import Terminal from './screens/Terminal.svelte';
  import Files from './screens/Files.svelte';
  import Plugins from './screens/Plugins.svelte';
  import JournalView from './screens/JournalView.svelte';
  import Keys from './screens/Keys.svelte';
  import UpdateModal from './components/UpdateModal.svelte';
  import Baseline from './components/Baseline.svelte';
  import { app, selectedServer, type Tab } from './lib/state.svelte';

  const server = $derived(selectedServer());

  // A screen comes from the side its tab is on.
  const order: Tab[] = ['overview', 'stats', 'security', 'services', 'docker', 'coolify', 'logs', 'playbooks', 'plugins', 'files', 'terminal', 'journal'];
  let last = { server: '', at: 0 };
  function slide(id: string, tab: Tab): string {
    const at = order.indexOf(tab);
    const d = last.server === id ? Math.sign(at - last.at) : 0;
    last = { server: id, at };
    return d ? `--dx:${d * 14}px;--dy:0` : '';
  }
</script>

{#if app.setup}
  <Setup />
{:else if app.ready || !app.firstLook}
<div class="shell">
  <Sidebar />
  <main>
    {#if !app.ready}
      <div class="empty">загрузка…</div>
    {:else if app.view === 'settings'}
      <Settings />
    {:else if app.view === 'keys'}
      <section class="content"><div class="inner"><Keys /></div></section>
    {:else if app.view === 'server' && server}
      <TopBar {server} />
      {#key server.ID + ' ' + app.tab}
      <section class="content" class:flush={app.tab === 'terminal'} style={untrack(() => slide(server.ID, app.tab))}>
        <div class="inner">
          {#if app.tab === 'overview'}<Overview {server} />
          {:else if app.tab === 'stats'}<Stats {server} />
          {:else if app.tab === 'security'}<Security {server} />
          {:else if app.tab === 'services'}<Services {server} />
          {:else if app.tab === 'docker'}<Docker {server} />
          {:else if app.tab === 'coolify'}<Coolify {server} />
          {:else if app.tab === 'logs'}<Logs {server} />
          {:else if app.tab === 'playbooks'}<Playbooks {server} />
          {:else if app.tab === 'plugins'}<Plugins {server} />
          {:else if app.tab === 'files'}<Files {server} />
          {:else if app.tab === 'terminal'}<Terminal {server} />
          {:else if app.tab === 'journal'}<JournalView {server} />
          {/if}
        </div>
      </section>
      {/key}
    {:else}
      <Welcome />
    {/if}
  </main>
</div>
{/if}

{#if app.wizard}
  <ServerWizard edit={app.wizard.edit} onclose={() => (app.wizard = null)} />
{/if}
{#if app.baseline}
  {@const bs = app.servers.find((s) => s.ID === app.baseline)}
  {#if bs}<Baseline server={bs} onclose={() => (app.baseline = '')} />{/if}
{/if}
{#if app.update && app.updateOpen}<UpdateModal update={app.update} onclose={() => (app.updateOpen = false)} />{/if}
<PromptModal />
{#if !app.setup}<CommandPalette />{/if}
<Toasts />

<style>
  .shell {
    display: grid;
    grid-template-columns: var(--sidebar-w) 1fr;
    height: 100vh;
    background: var(--bg);
  }
  main {
    display: flex;
    flex-direction: column;
    min-width: 0;
    height: 100vh;
    overflow: hidden; /* screens slide in from the side */
    background: var(--bg);
  }
  .content {
    flex: 1;
    min-height: 0;
    overflow: auto;
    padding: 18px 22px 26px;
  }
  .content.flush {
    padding: 0;
    overflow: hidden;
  }
  .inner {
    max-width: var(--content-max);
    margin: 0 auto;
    min-width: 0;
  }
  .content.flush .inner {
    max-width: none;
    height: 100%;
  }
</style>
