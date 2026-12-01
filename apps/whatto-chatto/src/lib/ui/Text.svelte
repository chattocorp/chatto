<script lang="ts">
  // Plain text in which a word between backticks is shown as code.
  let { text }: { text: string } = $props();

  const parts = $derived(text.split('`'));
</script>

{#each parts as part, i (i)}{#if i % 2}<code class="code">{part}</code>{:else}{part}{/if}{/each}
