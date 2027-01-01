<script lang="ts">
  import { keychainIn } from '../lib/platform';
  import Modal from './Modal.svelte';
  import { app } from '../lib/state.svelte';
  import { api } from '../lib/events';

  const prompt = $derived(app.prompts[0]);
  let text = $state('');
  let answers = $state<string[]>([]);
  let remember = $state(false);

  $effect(() => {
    if (prompt) {
      text = '';
      remember = false;
      answers = (prompt.questions ?? []).map(() => '');
    }
  });

  async function reply(ok: boolean) {
    if (!prompt) return;
    const p = prompt;
    app.prompts.shift();
    await api.AnswerPrompt(p.id, ok, text, answers, ok && remember);
  }

  function submit(e: Event) {
    e.preventDefault();
    void reply(true);
  }
</script>

{#if prompt}
  {#if prompt.kind === 'confirm'}
    <Modal title={prompt.title} onclose={() => reply(false)} width={560}>
      <pre class="body">{prompt.body}</pre>
      {#snippet footer()}
        <button class="btn" onclick={() => reply(false)}>Отмена</button>
        <button class="btn primary" onclick={() => reply(true)}>Доверять и запомнить</button>
      {/snippet}
    </Modal>
  {:else}
    <Modal title={prompt.title} onclose={() => reply(false)} width={460}>
      <form onsubmit={submit} class="form">
        {#if prompt.body}<p class="muted">{prompt.body}</p>{/if}
        {#if prompt.kind === 'secret'}
          <!-- svelte-ignore a11y_autofocus -->
          <input type="password" bind:value={text} autofocus autocomplete="off" placeholder="••••••••" />
          {#if prompt.can_remember}
            <label class="check"><input type="checkbox" bind:checked={remember} /> <span>Запомнить на этом компьютере</span></label>
            <p class="muted hint">Пароль будет храниться {keychainIn}, а не в файлах Bastion Terminal, и подставится при следующем подключении. Забыть его можно на обзоре сервера.</p>
          {/if}
        {:else}
          {#each prompt.questions ?? [] as q, i}
            <label>
              <span>{q}</span>
              <input type={prompt.echos?.[i] ? 'text' : 'password'} bind:value={answers[i]} autocomplete="off" />
            </label>
          {/each}
        {/if}
        <div class="actions">
          <button type="button" class="btn" onclick={() => reply(false)}>Отмена</button>
          <button type="submit" class="btn primary">Продолжить</button>
        </div>
      </form>
    </Modal>
  {/if}
{/if}

<style>
  .body {
    white-space: pre-wrap;
    font-family: var(--font-sans);
    font-size: 13.5px;
    margin: 0;
    line-height: 1.5;
  }
  .form {
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
  label {
    display: flex;
    flex-direction: column;
    gap: 4px;
    font-size: 12.5px;
    color: var(--text-2);
  }
  input {
    width: 100%;
    font-family: var(--font-mono);
  }
  .check {
    flex-direction: row;
    align-items: center;
    gap: 8px;
    cursor: pointer;
  }
  .check input {
    width: auto;
  }
  .hint {
    font-size: 11.5px;
    margin: -6px 0 0;
  }
  .actions {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
    margin-top: 4px;
  }
</style>
