<script module lang="ts">
  // Opens the palette from another component, such as the top bar.
  let requested = $state(0);
  export const openPalette = () => {
    requested++;
  };
</script>

<script lang="ts">
  // The command palette (Cmd-K or Ctrl-K): go to a page, a section, a record,
  // or a glossary term. The index is `search.json`, which the build writes.
  // The palette gets it when it opens for the first time.
  import { goto } from '$app/navigation';
  import { fuzzy } from '$lib/fuzzy';
  import type { SearchEntry, SearchKind } from '$lib/search';

  const ICONS: Record<SearchKind, string> = {
    page: 'icon-[lucide--file-text]',
    section: 'icon-[lucide--hash]',
    chapter: 'icon-[lucide--microscope]',
    adr: 'icon-[lucide--landmark]',
    fdr: 'icon-[lucide--puzzle]',
    term: 'icon-[lucide--book-a]'
  };
  const LIMIT = 50;

  interface Result {
    entry: SearchEntry;
    /** The positions in the label of the letters that match. */
    hits: Set<number>;
    score: number;
  }

  let dialog: HTMLDialogElement;
  let input = $state<HTMLInputElement>();
  let list = $state<HTMLUListElement>();
  let query = $state('');
  let selected = $state(0);
  let entries = $state<SearchEntry[] | null>(null);
  let failed = $state(false);

  async function load() {
    if (entries) return;
    try {
      const response = await fetch('/search.json');
      if (!response.ok) throw new Error(`search.json: ${response.status}`);
      entries = await response.json();
      failed = false;
    } catch {
      failed = true;
    }
  }

  // Each word of the query must match: in the label with fuzzy matching, or
  // literally in the context of the entry. At least one word must match the
  // label. A shorter label wins a tie.
  function match(entry: SearchEntry, words: string[]): Result | null {
    let score = entry.kind === 'page' ? 3 : 0;
    let inLabel = false;
    const hits = new Set<number>();
    for (const word of words) {
      const found = fuzzy(word, entry.label);
      if (found) {
        inLabel = true;
        score += found.score;
        found.positions.forEach((position) => hits.add(position));
      } else if (entry.where.toLowerCase().includes(word.toLowerCase())) score += word.length;
      else return null;
    }
    if (!inLabel) return null;
    return { entry, hits, score: score - entry.label.length / 50 };
  }

  const results = $derived.by((): Result[] => {
    if (!entries) return [];
    const words = query.trim().split(/\s+/).filter(Boolean);
    if (!words.length) {
      return entries
        .filter((entry) => entry.kind === 'page' || entry.kind === 'chapter')
        .map((entry) => ({ entry, hits: new Set<number>(), score: 0 }));
    }
    return entries
      .map((entry) => match(entry, words))
      .filter((result) => result !== null)
      .sort((a, b) => b.score - a.score)
      .slice(0, LIMIT);
  });

  /** A label as runs of letters that match and letters that do not. */
  function runs(label: string, hits: Set<number>) {
    const out: { text: string; hit: boolean }[] = [];
    for (let i = 0; i < label.length; i++) {
      const hit = hits.has(i);
      const last = out.at(-1);
      if (last && last.hit === hit) last.text += label[i];
      else out.push({ text: label[i], hit });
    }
    return out;
  }

  $effect(() => {
    list?.children[selected]?.scrollIntoView({ block: 'nearest' });
  });

  $effect(() => {
    if (requested) open();
  });

  function open() {
    if (dialog.open) return;
    query = '';
    selected = 0;
    dialog.showModal();
    input?.select();
    load();
  }

  async function go(entry: SearchEntry | undefined) {
    if (!entry) return;
    dialog.close();
    await goto(entry.href);
  }

  function onwindowkey(event: KeyboardEvent) {
    if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') {
      event.preventDefault();
      if (dialog.open) dialog.close();
      else open();
    }
  }

  function oninputkey(event: KeyboardEvent) {
    const count = Math.max(results.length, 1);
    if (event.key === 'ArrowDown') selected = (selected + 1) % count;
    else if (event.key === 'ArrowUp') selected = (selected - 1 + count) % count;
    else if (event.key === 'Enter') go(results[selected]?.entry);
    else return;
    event.preventDefault();
  }
</script>

<svelte:window onkeydown={onwindowkey} />

<dialog
  bind:this={dialog}
  onclick={(event) => event.target === dialog && dialog.close()}
  class="bg-raised text-ink backdrop:bg-bg/70 m-0 mx-auto mt-[12vh] w-[min(640px,calc(100vw-2rem))] overflow-hidden rounded-xl p-0 shadow-2xl backdrop:backdrop-blur-sm"
  aria-label="Search the site"
>
  <div class="border-rule flex items-center gap-3 border-b px-4">
    <span class="icon-[lucide--search] text-dim size-4 shrink-0"></span>
    <input
      bind:this={input}
      bind:value={query}
      oninput={() => (selected = 0)}
      onkeydown={oninputkey}
      placeholder="Search pages, records, and terms"
      class="text-ink placeholder:text-faint h-14 w-full bg-transparent text-[15px] outline-none"
      role="combobox"
      aria-expanded="true"
      aria-controls="palette-results"
      aria-activedescendant="palette-{selected}"
      autocomplete="off"
      spellcheck="false"
    />
    <kbd class="bg-panel text-dim shrink-0 rounded px-1.5 py-0.5 text-[10.5px]">Esc</kbd>
  </div>

  <ul
    bind:this={list}
    id="palette-results"
    role="listbox"
    class="m-0 max-h-[min(60vh,480px)] list-none overflow-y-auto p-2 [scrollbar-width:thin]"
  >
    {#each results as { entry, hits }, i (entry.href)}
      <li id="palette-{i}" role="option" aria-selected={i === selected}>
        <a
          href={entry.href}
          onclick={(event) => {
            event.preventDefault();
            go(entry);
          }}
          onmousemove={() => (selected = i)}
          class="flex items-center gap-3 rounded-md px-3 py-2 no-underline {i === selected
            ? 'bg-accent/12 text-ink'
            : 'text-soft'}"
        >
          <span
            class="{ICONS[entry.kind]} size-4 shrink-0 {i === selected
              ? 'text-accent'
              : 'text-faint'}"
          ></span>
          <span class="min-w-0 flex-1 truncate text-[14.5px]"
            >{#each runs(entry.label, hits) as run, k (k)}{#if run.hit}<mark
                  class="text-accent bg-transparent font-medium">{run.text}</mark
                >{:else}{run.text}{/if}{/each}</span
          >
          <span class="text-dim shrink-0 text-[12px]">{entry.where}</span>
        </a>
      </li>
    {:else}
      <li class="text-dim px-3 py-6 text-center text-sm">
        {#if failed}The search index did not load.{:else if entries}No result.{:else}Loading…{/if}
      </li>
    {/each}
  </ul>
</dialog>
