<script lang="ts">
  import { glide } from '../../lib/motion';
  import { channels, channelGroups } from '../../lib/coolify-fields';
  import SettingsForm from './SettingsForm.svelte';

  let { server }: { server: string } = $props();
  let channel = $state('telegram');
</script>

<nav class="cf-subnav" use:glide>
  {#each channels as [id, label]}<button class="cf-sub" class:active={channel === id} onclick={() => (channel = id)}>{label}</button>{/each}
</nav>
<div class="card">
  {#key channel}
    <SettingsForm {server} path={`/notifications/${channel}`} groups={(o) => channelGroups(channel, o)} note="Отправить пробное сообщение можно в панели Coolify: через API этого сделать нельзя." />
  {/key}
</div>
