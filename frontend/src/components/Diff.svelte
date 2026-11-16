<script lang="ts">
  let { text = '' }: { text?: string } = $props();
  const lines = $derived(text.replace(/\n$/, '').split('\n'));
  function cls(l: string): string {
    if (l.startsWith('+++') || l.startsWith('---')) return 'meta';
    if (l.startsWith('@@')) return 'hunk';
    if (l.startsWith('+')) return 'add';
    if (l.startsWith('-')) return 'del';
    return '';
  }
</script>

<pre class="diff selectable">{#each lines as l}<span class="line {cls(l)}">{l}</span>
{/each}</pre>

<style>
  .diff {
    margin: 0;
    padding: 10px 12px;
    background: var(--bg);
    border: 1px solid var(--border);
    border-radius: var(--radius-s);
    overflow: auto;
    font-size: 12px;
    line-height: 1.5;
    white-space: pre;
  }
  .line {
    display: inline-block;
    min-width: 100%;
  }
  .add {
    color: var(--mint);
    background: var(--mint-bg);
  }
  .del {
    color: var(--rose);
    background: var(--rose-bg);
  }
  .hunk {
    color: var(--sky);
  }
  .meta {
    color: var(--text-4);
  }
</style>
