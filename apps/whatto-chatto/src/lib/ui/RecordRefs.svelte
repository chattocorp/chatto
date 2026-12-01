<script lang="ts">
  // Links to the records behind a statement. Each chip shows the record ID,
  // and the title of the record is its tooltip.
  import type { RecordSummary } from '$lib/server/records';

  let {
    ids,
    records,
    class: klass = ''
  }: { ids: string[]; records: Record<string, RecordSummary>; class?: string } = $props();
</script>

{#if ids.length}
  <p class="m-0 flex flex-wrap gap-1.5 {klass}">
    {#each ids as id (id)}
      <a
        href="/records/{id}"
        title={records[id]?.title}
        class="bg-accent/10 text-accent hover:bg-accent/20 inline-flex items-center rounded-full px-2.5 py-0.5 font-mono text-[11.5px] no-underline transition-colors"
        >{id}</a
      >
    {/each}
  </p>
{/if}
