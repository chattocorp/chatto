<script lang="ts">
  import PageHeader from '$lib/shell/PageHeader.svelte';
  import { SITE } from '$lib/site';
  import ChapterCard from '$lib/ui/ChapterCard.svelte';

  let { data } = $props();
</script>

<svelte:head>
  <title>Deep dives · {SITE}</title>
  <meta
    name="description"
    content="Each part of Chatto, explained in detail, with the decisions behind it."
  />
</svelte:head>

<main class="max-w-wide mx-auto px-4 pt-28 md:px-8 md:pt-32">
  <PageHeader kicker="Deep dives" icon="icon-[lucide--microscope]" title="One part at a time">
    <p class="m-0">
      Each chapter explains one part of Chatto in detail. Read them in sequence, or go to the part
      that you want to understand. Each chapter names the records that decided how the part works.
    </p>
  </PageHeader>

  <ol class="m-0 grid list-none gap-5 p-0 sm:grid-cols-2 lg:grid-cols-3">
    {#each data.deepDives as chapter (chapter.slug)}
      <li><ChapterCard {chapter} /></li>
    {/each}
  </ol>
</main>
