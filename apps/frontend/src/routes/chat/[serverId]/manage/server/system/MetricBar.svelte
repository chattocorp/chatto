<!-- @component A visual comparison for values already printed in table cells. -->
<script lang="ts">
  let { value, total }: { value: number; total: number } = $props();
</script>

{#if total > 0}
  <div aria-hidden="true" class="mt-1.5 h-1.5 min-w-16 overflow-hidden rounded-full bg-action/10">
    <div
      class="h-full rounded-full bg-action"
      style:width={Math.min(100, (100 * value) / total) + '%'}
    ></div>
  </div>
{/if}
