<script lang="ts">
  import OnThisPage from '$lib/shell/OnThisPage.svelte';
  import { REPO_BLOB, SITE } from '$lib/site';
  import { chapterColours } from '$lib/ui/chapter-colours';
  import StatusChip from '$lib/ui/StatusChip.svelte';

  let { data } = $props();
  const chapter = $derived(data.chapter);
  const colours = $derived(chapterColours(chapter.number));
  const neighbours = $derived([
    { direction: 'previous', chapter: chapter.previous },
    { direction: 'next', chapter: chapter.next }
  ] as const);
</script>

<svelte:head>
  <title>{chapter.title} · {SITE}</title>
  <meta name="description" content={chapter.summary} />
</svelte:head>

<div
  class="max-w-wide mx-auto grid gap-x-16 px-4 pt-28 md:px-8 md:pt-32 xl:grid-cols-[minmax(0,1fr)_240px]"
>
  <main class="max-w-[74ch] min-w-0">
    <header class="relative mb-12 pb-2">
      <!-- The number of the chapter, very large, behind the title. -->
      <span
        class="pointer-events-none absolute -top-16 right-0 text-[220px] leading-none font-bold tracking-tighter select-none md:text-[300px] {colours.numeral}"
        aria-hidden="true">{chapter.number}</span
      >
      <p class="text-dim relative m-0 mb-6 flex items-center gap-1.5 text-[14px]">
        <a href="/deep-dives" class="text-dim hover:text-accent no-underline">Deep dives</a>
        <span class="icon-[lucide--chevron-right] text-faint size-3.5"></span>
        <span>Chapter {chapter.number} of {data.total}</span>
      </p>
      <span class="relative grid size-14 place-items-center rounded-2xl {colours.badge}">
        <span class="{chapter.icon} size-7"></span>
      </span>
      <h1
        class="text-ink relative m-0 mt-6 text-5xl leading-[0.95] font-bold tracking-[-0.04em] md:text-7xl"
      >
        {chapter.title}
      </h1>
      <p class="text-soft relative m-0 mt-6 text-xl leading-relaxed font-light md:text-2xl">
        {chapter.summary}
      </p>
      <p class="text-dim relative m-0 mt-5 flex flex-wrap items-center gap-x-4 gap-y-1 text-[14px]">
        <span class="flex items-center gap-1.5"
          ><span class="icon-[lucide--clock] size-3.5"></span>{chapter.minutes} min</span
        >
        {#if data.reviewed}
          <span class="flex items-center gap-1.5"
            ><span class="icon-[lucide--badge-check] size-3.5"></span>Checked against its records on {data.reviewed}</span
          >
        {/if}
        <a
          href="{REPO_BLOB}/{chapter.source}"
          class="text-dim hover:text-accent flex items-center gap-1.5 no-underline"
        >
          <span class="icon-[lucide--file-code] size-3.5"></span>Source file
        </a>
      </p>
    </header>

    <article class="prose prose-chapter">
      <!-- Rendered from the chapter file at build time, raw HTML disabled -->
      {@html chapter.html}
    </article>

    <section class="border-rule mt-16 border-t pt-8">
      <h2 class="eyebrow m-0 flex items-center gap-2">
        <span class="icon-[lucide--library] size-3.5"></span>The records behind this chapter
      </h2>
      <ul class="bg-raised m-0 mt-4 list-none overflow-hidden rounded-2xl p-0">
        {#each chapter.records as record (record.id)}
          <li class="border-rule border-b last:border-b-0">
            <a
              href="/records/{record.id}"
              class="group hover:bg-panel grid grid-cols-[4.5rem_minmax(0,1fr)] items-baseline gap-x-4 gap-y-1 px-5 py-3 no-underline transition-colors sm:grid-cols-[4.5rem_minmax(0,1fr)_auto]"
            >
              <span class="text-dim group-hover:text-accent font-mono text-[12.5px]"
                >{record.id}</span
              >
              <span class="text-ink group-hover:text-accent text-[15.5px]">{record.title}</span>
              <span class="col-start-2 sm:col-start-auto"
                ><StatusChip status={record.status} tone={record.tone} /></span
              >
            </a>
          </li>
        {/each}
      </ul>
    </section>

    <nav class="mt-10 grid gap-3 sm:grid-cols-2" aria-label="Adjacent chapters">
      {#each neighbours as { direction, chapter: other } (direction)}
        {#if other}
          <a
            href="/deep-dives/{other.slug}"
            class="group bg-raised rounded-2xl p-5 no-underline transition duration-300 hover:-translate-y-1 {direction ===
            'next'
              ? 'hover:rotate-1 sm:col-start-2 sm:text-right'
              : 'hover:-rotate-1'}"
          >
            <span
              class="eyebrow flex items-center gap-1.5 {direction === 'next'
                ? 'sm:justify-end'
                : ''}"
            >
              {#if direction === 'previous'}
                <span class="icon-[lucide--arrow-left] size-3.5"></span>Chapter {other.number}
              {:else}
                Chapter {other.number}<span class="icon-[lucide--arrow-right] size-3.5"></span>
              {/if}
            </span>
            <span
              class="text-ink group-hover:text-accent mt-2 block text-[19px] font-semibold tracking-tight"
              >{other.title}</span
            >
          </a>
        {/if}
      {/each}
    </nav>
  </main>

  <aside class="hidden xl:block"><OnThisPage headings={chapter.headings} /></aside>
</div>
