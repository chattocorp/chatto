<script lang="ts">
  import Meta from '$lib/shell/Meta.svelte';
  import OnThisPage from '$lib/shell/OnThisPage.svelte';
  import { REPO_BLOB, SITE } from '$lib/site';
  import StatusChip from '$lib/ui/StatusChip.svelte';

  let { data } = $props();
  const record = $derived(data.record);
  const adr = $derived(record.kind === 'adr');
  const dateLabel = $derived(adr ? 'Decided' : 'Last reviewed');
  // The date is in the head of the page, so the list of fields does not repeat it.
  const fields = $derived(
    record.fields.filter((field) => field.key !== 'Date' && field.key !== 'Last reviewed')
  );
  const neighbours = $derived([
    { direction: 'previous', record: record.previous },
    { direction: 'next', record: record.next }
  ] as const);
</script>

<Meta
  article
  title="{record.id}: {record.title}"
  description="{adr
    ? 'An architecture decision record'
    : 'A feature record'} of Chatto. Status: {record.status}."
/>

<div
  class="max-w-wide mx-auto grid gap-x-16 px-4 pt-28 md:px-8 md:pt-32 xl:grid-cols-[minmax(0,1fr)_220px]"
>
  <main class="max-w-[76ch] min-w-0">
    <header class="border-rule mb-10 border-b pb-8">
      <p class="text-dim m-0 mb-6 flex items-center gap-1.5 text-[14px]">
        <a href="/records" class="text-dim hover:text-accent no-underline">Records</a>
        <span class="icon-[lucide--chevron-right] text-faint size-3.5"></span>
        <span>{adr ? 'Architecture decision' : 'Feature record'}</span>
      </p>
      <p class="kicker m-0 mb-4 flex items-center gap-2">
        <span class="{adr ? 'icon-[lucide--landmark]' : 'icon-[lucide--puzzle]'} size-4"></span>
        <span class="font-mono tracking-normal">{record.id}</span>
      </p>
      <h1
        class="text-ink m-0 text-3xl leading-tight font-light tracking-tight md:text-[42px] [&_code]:text-[0.85em]"
      >
        <!-- Rendered from the repository's own index at build time -->
        {@html record.titleHtml}
      </h1>
      <div class="text-dim mt-6 flex flex-wrap items-center gap-x-4 gap-y-2 text-[14px]">
        <StatusChip status={record.status} tone={record.tone} />
        {#if record.date}<span>{dateLabel} {record.date}</span>{/if}
        <a
          href="{REPO_BLOB}/{record.source}"
          class="text-dim hover:text-accent inline-flex items-center gap-1.5 no-underline"
        >
          <span class="icon-[lucide--file-code] size-3.5"></span>Source file
        </a>
      </div>

      {#if record.statusNote}
        <p
          class="prose m-0 mt-6 rounded-xl px-5 py-4 text-[15.5px] {record.tone === 'retired' ||
          record.tone === 'partial'
            ? 'bg-warn/10'
            : 'bg-panel'}"
        >
          <!-- Rendered from the record at build time, raw HTML disabled -->
          {@html record.statusNote}
        </p>
      {/if}

      {#if fields.length}
        <dl
          class="m-0 mt-6 grid gap-x-6 gap-y-2 text-[15px] sm:grid-cols-[max-content_minmax(0,1fr)]"
        >
          {#each fields as field (field.key)}
            <dt class="text-dim">{field.key}</dt>
            <dd class="prose m-0 text-[15px]">
              <!-- Rendered from the record at build time, raw HTML disabled -->
              {@html field.html}
            </dd>
          {/each}
        </dl>
      {/if}
    </header>

    <article class="prose">
      <!-- Rendered from the record at build time, raw HTML disabled -->
      {@html record.html}
    </article>

    {#if record.mentionedBy.length}
      <section class="border-rule mt-16 border-t pt-8">
        <h2 class="eyebrow m-0 flex items-center gap-2">
          <span class="icon-[lucide--corner-down-left] size-3.5"></span>Records that name this
          record
        </h2>
        <ul class="m-0 mt-4 grid list-none gap-x-8 gap-y-1 p-0 sm:grid-cols-2">
          {#each record.mentionedBy as other (other.id)}
            <li>
              <a
                href="/records/{other.id}"
                class="group flex items-baseline gap-3 py-1 no-underline"
              >
                <span class="text-dim group-hover:text-accent shrink-0 font-mono text-[12px]"
                  >{other.id}</span
                >
                <span
                  class="truncate text-[15px] {other.tone === 'retired'
                    ? 'text-dim'
                    : 'text-soft'} group-hover:text-accent">{other.title}</span
                >
              </a>
            </li>
          {/each}
        </ul>
      </section>
    {/if}

    <nav
      class="border-rule mt-12 grid gap-3 border-t pt-8 sm:grid-cols-2"
      aria-label="Adjacent records"
    >
      {#each neighbours as { direction, record: other } (direction)}
        {#if other}
          <a
            href="/records/{other.id}"
            class="group bg-raised rounded-xl p-4 no-underline transition hover:-translate-y-0.5 {direction ===
            'next'
              ? 'sm:col-start-2 sm:text-right'
              : ''}"
          >
            <span
              class="eyebrow flex items-center gap-1.5 {direction === 'next'
                ? 'sm:justify-end'
                : ''}"
            >
              {#if direction === 'previous'}
                <span class="icon-[lucide--arrow-left] size-3.5"></span>Previous
              {:else}
                Next<span class="icon-[lucide--arrow-right] size-3.5"></span>
              {/if}
            </span>
            <span class="text-ink group-hover:text-accent mt-2 block text-[15.5px]">
              <span class="text-dim font-mono text-[12px]">{other.id}</span>
              {other.title}
            </span>
          </a>
        {/if}
      {/each}
    </nav>
  </main>

  <aside class="hidden xl:block"><OnThisPage headings={record.headings} /></aside>
</div>
