<script lang="ts">
  import type { RecordKind } from '$lib/server/records';
  import PageHeader from '$lib/shell/PageHeader.svelte';
  import { SITE } from '$lib/site';
  import StatusChip from '$lib/ui/StatusChip.svelte';

  let { data } = $props();

  const KINDS: { kind: RecordKind; title: string; icon: string; text: string }[] = [
    {
      kind: 'adr',
      title: 'Architecture decisions',
      icon: 'icon-[lucide--landmark]',
      text: 'Decisions that apply to more than one feature.'
    },
    {
      kind: 'fdr',
      title: 'Feature records',
      icon: 'icon-[lucide--puzzle]',
      text: 'The behavior of one feature and the reasons for its design.'
    }
  ];
  const FILTERS: { value: RecordKind | 'all'; label: string }[] = [
    { value: 'all', label: 'All' },
    { value: 'adr', label: 'Decisions' },
    { value: 'fdr', label: 'Features' }
  ];

  let kind = $state<RecordKind | 'all'>('all');
  let history = $state(false);
  let query = $state('');

  const retired = $derived(data.records.filter((record) => record.tone === 'retired').length);
  const words = $derived(query.toLowerCase().split(/\s+/).filter(Boolean));
  const shown = $derived(
    data.records.filter((record) => {
      if (kind !== 'all' && record.kind !== kind) return false;
      // A search also finds replaced records, so a reader can find a record by its number.
      if (!history && !words.length && record.tone === 'retired') return false;
      const text = `${record.id} ${record.title} ${record.status}`.toLowerCase();
      return words.every((word) => text.includes(word));
    })
  );
</script>

<svelte:head>
  <title>Records · {SITE}</title>
  <meta
    name="description"
    content="The architecture decision records and feature records of Chatto."
  />
</svelte:head>

<main class="max-w-wide mx-auto px-4 pt-28 md:px-8 md:pt-32">
  <PageHeader
    kicker="Records"
    icon="icon-[lucide--library]"
    title="Decisions, and the reasons for them"
  >
    <p class="m-0">
      The Chatto team writes down each important decision when it makes the decision. These pages
      show the files in <code class="code">docs/adr/</code> and <code class="code">docs/fdr/</code> of
      the repository.
    </p>
  </PageHeader>

  <div class="flex flex-wrap items-center gap-x-5 gap-y-3">
    <div class="bg-panel flex rounded-full p-1" role="group" aria-label="Kind of record">
      {#each FILTERS as filter (filter.value)}
        <button
          class="rounded-full px-4 py-1.5 text-[14px] transition-colors {kind === filter.value
            ? 'bg-raised text-ink shadow-sm'
            : 'text-dim hover:text-ink'}"
          aria-pressed={kind === filter.value}
          onclick={() => (kind = filter.value)}>{filter.label}</button
        >
      {/each}
    </div>

    <label
      class="bg-panel flex min-w-[220px] flex-1 items-center gap-2.5 rounded-full px-4 py-2 sm:max-w-xs"
    >
      <span class="icon-[lucide--search] text-dim size-4 shrink-0"></span>
      <span class="sr-only">Filter the records</span>
      <input
        bind:value={query}
        type="search"
        placeholder="Filter by number, title, or status"
        class="text-ink placeholder:text-faint w-full bg-transparent text-[14px] outline-none"
      />
    </label>

    <label class="text-soft flex cursor-pointer items-center gap-2.5 text-[14px]">
      <input type="checkbox" bind:checked={history} class="accent-accent size-4" />
      Show the {retired} superseded records
    </label>

    <p class="text-dim m-0 text-[14px] md:ml-auto" aria-live="polite">
      {shown.length} of {data.records.length} records
    </p>
  </div>

  {#each KINDS as group (group.kind)}
    {@const items = shown.filter((record) => record.kind === group.kind)}
    {#if kind === 'all' || kind === group.kind}
      <section class="mt-14">
        <h2 class="eyebrow m-0 flex items-center gap-2 text-[12.5px]">
          <span class="{group.icon} text-accent size-4"></span>{group.title}
          <span class="text-faint font-mono tracking-normal">{items.length}</span>
        </h2>
        <p class="text-dim m-0 mt-2 text-[15px]">{group.text}</p>
        <ul class="bg-raised m-0 mt-5 list-none overflow-hidden rounded-2xl p-0">
          {#each items as record (record.id)}
            <li class="border-rule border-b last:border-b-0">
              <a
                href="/records/{record.id}"
                class="group hover:bg-panel grid grid-cols-[4.5rem_minmax(0,1fr)] items-baseline gap-x-4 gap-y-1 px-5 py-3 no-underline transition-colors md:grid-cols-[4.5rem_minmax(0,1fr)_auto_6rem]"
              >
                <span class="text-dim group-hover:text-accent font-mono text-[12.5px]"
                  >{record.id}</span
                >
                <span
                  class="text-[15.5px] {record.tone === 'retired'
                    ? 'text-dim'
                    : 'text-ink'} group-hover:text-accent [&_code]:text-[0.9em]"
                >
                  <!-- Rendered from the repository's own index at build time -->
                  {@html record.titleHtml}
                </span>
                <span class="col-start-2 md:col-start-auto"
                  ><StatusChip status={record.status} tone={record.tone} /></span
                >
                <span class="text-faint hidden text-right font-mono text-[12px] md:block"
                  >{record.date}</span
                >
              </a>
            </li>
          {:else}
            <li class="text-dim px-5 py-8 text-center text-[15px]">
              No record matches the filter.
            </li>
          {/each}
        </ul>
      </section>
    {/if}
  {/each}
</main>
