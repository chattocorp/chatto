<script lang="ts">
  let {
    error
  }: {
    error?: string | null;
  } = $props();
</script>

{#if error}
  <div class="text-sm text-error" role="alert">{error}</div>
{/if}
