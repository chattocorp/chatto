<!--
@component

Full emoji picker with search and categories.
Pure content component — rendered inside a ContextMenu by the parent.
The category strip follows the scroll position. Search and keyboard navigation share the same grid.

**Props:**
- `serverId` - The active server. Used to scope the per-server "Recently used" list.
- `mode` - Insert a shortcode, send a reaction name and ID, or limit choices to Unicode.
- `onSelect` - Callback when an emoji is selected
- `onClose` - Callback to dismiss the picker (Escape key)
-->
<script lang="ts">
  import { hasEmojiUpload, useEmojiUpload } from './emojiUpload';
  import {
    customChoices,
    recentChoices,
    usePickerSource,
    type PickerSource
  } from '$lib/emojiChoices';
  import type { EmojiResult } from '$lib/emoji';
  import EmojiChoiceImage from './EmojiChoiceImage.svelte';
  import { hasMenuContext, useMenuContext } from '$lib/ui';
  import { tick } from 'svelte';
  import { emojiToneBase } from '$lib/emojiTones';
  import { m } from '$lib/i18n/messages';
  import { emojiToName, searchEmojis, EMOJI_BY_CATEGORY, emojiWithTone } from '$lib/emoji';
  import { emojiPreferences } from '$lib/state/emojiPreferences.svelte';
  import EmojiToneSelector from './EmojiToneSelector.svelte';
  import { shouldAutoFocus } from '$lib/utils/shouldAutoFocus';
  import { getRecentEmojis } from '$lib/state/recentEmojis.svelte';

  type PickerEntry = Omit<EmojiResult, 'tags'>;

  const upload = hasEmojiUpload() ? useEmojiUpload() : undefined;
  const menu = hasMenuContext() ? useMenuContext() : undefined;
  const scopedSource = usePickerSource();
  let {
    serverId,
    source,
    mode = 'composer',
    onSelect,
    onClose
  }: {
    serverId: string;
    source?: PickerSource;
    mode?: 'composer' | 'reaction' | 'unicode';
    onSelect: (emoji: string, customId?: string) => void;
    onClose: () => void;
  } = $props();

  let query = $state('');
  let qualifying = $state<string | null>(null);
  // Keep the source button and grid mounted so Escape restores focus and scroll.
  let returnFocus: HTMLButtonElement | null = null;

  const recentStore = $derived(getRecentEmojis(serverId));
  const catalogue = $derived(mode === 'unicode' ? undefined : (source ?? scopedSource(serverId)));
  const recent = $derived(recentChoices(recentStore.recent, catalogue));
  const canUpload = $derived(
    upload &&
      mode !== 'unicode' &&
      scopedSource(serverId)?.permissions?.canCreateEmojis &&
      scopedSource(serverId)?.customEmojis?.status !== 'unsupported'
  );
  const custom = $derived(customChoices(catalogue));

  const searchResults = $derived(
    query.trim()
      ? searchEmojis(query.trim(), 50, custom).map((result) =>
          result.custom
            ? result
            : { ...result, ...emojiWithTone(result.name, emojiPreferences.tone) }
        )
      : []
  );
  const categories = $derived(
    EMOJI_BY_CATEGORY.map((category) => ({
      ...category,
      emojis: category.emojis.map((entry) => emojiWithTone(entry.name, emojiPreferences.tone))
    }))
  );
  const isSearching = $derived(query.trim().length > 0);

  const sections = $derived([
    ...(recent.length ? [{ name: m('emoji.recently_used'), icon: '🕘', emojis: recent }] : []),
    ...(custom.length || canUpload
      ? [{ name: m('emoji.custom'), icon: '✨', emojis: custom }]
      : []),
    ...categories
  ]);
  let input: HTMLInputElement;
  let results: HTMLDivElement;
  let strip: HTMLDivElement;
  let active = $state(0);
  // Focus can scroll another heading into view. Keep the preview on the choice.
  let preview = $state.raw<PickerEntry>();
  const shown = $derived<PickerEntry | undefined>(
    preview?.custom
      ? custom.find((entry) => entry.custom?.id === preview?.custom?.id)
      : (preview ?? (isSearching ? searchResults[0] : sections[active]?.emojis[0]))
  );

  function resetResults() {
    preview = undefined;
    active = 0;
    results.scrollTop = 0;
    strip.scrollLeft = 0;
  }

  function clearSearch() {
    query = '';
    resetResults();
    input.focus();
  }

  function trackSection() {
    if (isSearching || qualifying) return;
    let index = 0;
    while (
      index + 1 < results.children.length &&
      (results.children[index + 1] as HTMLElement).offsetTop <= results.scrollTop + 1
    )
      index++;
    if (index === active) return;
    active = index;
    const tab = strip.children[index] as HTMLElement;
    // Scroll only the strip. scrollIntoView can move the enclosing sheet.
    strip.scrollLeft +=
      tab.getBoundingClientRect().left -
      strip.getBoundingClientRect().left +
      (tab.offsetWidth - strip.clientWidth) / 2;
  }

  async function jump(index: number, keyboard: boolean) {
    query = '';
    preview = undefined;
    await tick();
    const section = results?.children[index] as HTMLElement | undefined;
    if (!section) return;
    results.scrollTop = section.offsetTop;
    if (keyboard) {
      const first =
        section.querySelector<HTMLButtonElement>('.grid button') ?? section.querySelector('button');
      first?.focus({ preventScroll: true });
    }
  }

  // A short final row must not shift the column in the next category.
  function moveInGrid(target: HTMLButtonElement, key: string) {
    const grid = target.parentElement!;
    const columns = getComputedStyle(grid).gridTemplateColumns.split(' ').length;
    const index = Array.from(grid.children).indexOf(target);
    const column = index % columns;
    const vertical = key === 'ArrowUp' || key === 'ArrowDown';
    const forward = vertical
      ? key === 'ArrowDown'
      : (key === 'ArrowRight') !== grid.matches(':dir(rtl)');
    const next = index + (forward ? 1 : -1) * (vertical ? columns : 1);
    if (
      next >= 0 &&
      (!vertical ? next < grid.childElementCount : next - column < grid.childElementCount)
    ) {
      (grid.children[Math.min(next, grid.childElementCount - 1)] as HTMLButtonElement).focus();
      return;
    }
    const grids = Array.from(results.querySelectorAll<HTMLElement>('.grid:has(button)'));
    const adjacent = grids[grids.indexOf(grid) + (forward ? 1 : -1)];
    if (!adjacent) {
      if (key === 'ArrowUp') input.focus();
      return;
    }
    const last = adjacent.childElementCount - 1;
    const row = forward ? 0 : last - (last % columns);
    const destination = vertical ? Math.min(row + column, last) : forward ? 0 : last;
    (adjacent.children[destination] as HTMLButtonElement).focus();
  }

  function navigate(event: KeyboardEvent) {
    if (event.isComposing || event.altKey || event.ctrlKey || event.metaKey) return;
    if (event.target === input) {
      const first = results.querySelector<HTMLButtonElement>('.grid button');
      if (!first) return;
      if (event.key === 'ArrowDown') first.focus();
      else if (event.key === 'Enter' && isSearching) first.click();
      else return;
    } else {
      const target = event.target;
      if (
        !(target instanceof HTMLButtonElement) ||
        !target.matches('.grid button') ||
        !event.key.startsWith('Arrow')
      )
        return;
      moveInGrid(target, event.key);
    }
    event.preventDefault();
    event.stopPropagation();
  }

  function focusSearchInput(node: HTMLInputElement) {
    if (shouldAutoFocus()) queueMicrotask(() => node.focus());
  }

  function back() {
    if (qualifying) backToResults();
    else if (query) clearSearch();
    else onClose();
  }

  function handleKeydown(e: KeyboardEvent) {
    if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      back();
    } else if (!qualifying) navigate(e);
  }

  function selectEmoji(emoji: string) {
    recentStore.record(emoji);
    onSelect(emoji);
  }

  function selectCustom(entry: PickerEntry) {
    if (!entry.custom) return;
    recentStore.recordCustom(entry.custom.id);
    onSelect(mode === 'reaction' ? entry.name : entry.emoji, entry.custom.id);
  }

  function backToResults() {
    qualifying = null;
    void tick().then(() => returnFocus?.focus());
  }

  function chooseEmoji(entry: { name: string; emoji: string }, button: HTMLButtonElement) {
    const baseName = emojiToneBase(entry.name);
    if (baseName && emojiPreferences.savedTone === null) {
      returnFocus = button;
      qualifying = baseName;
    } else {
      selectEmoji(entry.emoji);
    }
  }
</script>

{#snippet grid(entries: PickerEntry[], isRecent = false)}
  <div
    class="grid grid-cols-[repeat(auto-fill,minmax(44px,1fr))] compact-density:grid-cols-[repeat(auto-fill,minmax(36px,1fr))]"
  >
    {#each entries as entry, index (entry.name)}
      <button
        type="button"
        class="flex min-h-11 cursor-pointer items-center justify-center rounded-lg text-2xl hover:bg-action/10 focus-visible:bg-action/10 active:bg-surface-hover compact-density:min-h-9 compact-density:text-xl"
        tabindex={index === 0 ? 0 : -1}
        onpointermove={() => (preview = entry)}
        onfocus={() => (preview = entry)}
        onclick={(event) => {
          if (entry.custom) selectCustom(entry);
          else if (isRecent) selectEmoji(entry.emoji);
          else chooseEmoji(entry, event.currentTarget);
        }}
        title={isRecent && !entry.custom ? undefined : entry.name}
      >
        {#if entry.custom}
          <EmojiChoiceImage custom={entry.custom} name={entry.name} />
        {:else}
          {entry.emoji}
        {/if}
      </button>
    {/each}
  </div>
{/snippet}

<!-- Escape returns to results before dismissing the picker. -->
<!-- svelte-ignore a11y_no_static_element_interactions -->
<div
  class="flex w-96 max-w-full flex-col gap-2 in-data-[menu-presentation=sheet]:w-full compact-density:gap-1"
  {@attach () => menu?.registerSubmenu?.(back)}
  onkeydown={handleKeydown}
>
  {#if qualifying}
    <div class="menu-section">
      <button type="button" class="menu-item" onclick={backToResults}>
        <span class="iconify icon-[uil--arrow-left]" aria-hidden="true"></span>
        {m('common.back')}
      </button>
    </div>
    <EmojiToneSelector name={qualifying} onSelect={(choice) => selectEmoji(choice.emoji)} />
  {/if}
  <div class={qualifying ? 'hidden' : 'contents'}>
    <div class="flex min-w-0 flex-col gap-1 menu-section p-2">
      <div
        class="flex items-center gap-2 rounded-lg bg-surface ps-3 text-muted focus-within:ring-2 focus-within:ring-action"
      >
        <span aria-hidden="true" class="iconify icon-[uil--search] shrink-0 text-lg"></span>
        <input
          {@attach focusSearchInput}
          bind:this={input}
          bind:value={query}
          oninput={resetResults}
          type="text"
          placeholder={m('emoji.search_placeholder')}
          aria-label={m('emoji.search_placeholder')}
          class="h-11 min-w-0 flex-1 text-base text-text outline-none placeholder:text-muted compact-density:h-9 compact-density:text-sm"
        />
        {#if query}
          <button
            type="button"
            class="flex size-11 cursor-pointer items-center justify-center rounded-lg hover:bg-surface-hover compact-density:size-9"
            aria-label={m('common.clear')}
            onclick={clearSearch}
          >
            <span aria-hidden="true" class="iconify icon-[uil--times] text-lg"></span>
          </button>
        {/if}
      </div>
      <div
        bind:this={results}
        onscroll={trackSection}
        class="relative h-[min(48dvh,20rem)] [scrollbar-width:thin] overflow-y-auto overscroll-contain in-data-[menu-presentation=sheet]:h-[min(52dvh,24rem,calc(var(--modal-viewport-height,100dvh)-11rem))]"
      >
        {#if isSearching}
          {#if searchResults.length === 0}
            <div
              role="status"
              class="flex h-full flex-col items-center justify-center gap-3 text-sm text-muted"
            >
              <span aria-hidden="true" class="text-4xl">🫥</span>
              {m('emoji.no_results')}
            </div>
          {:else}
            {@render grid(searchResults)}
          {/if}
        {:else}
          {#each sections as section (section.name)}
            <div class="pt-2 last:min-h-full">
              <div
                class="mb-1 flex items-center justify-between px-1 text-sm font-semibold text-muted compact-density:text-xs"
              >
                {section.name}
                {#if section.emojis === custom && canUpload}
                  <button
                    type="button"
                    class="flex size-11 cursor-pointer items-center justify-center rounded hover:bg-surface-hover compact-density:size-9"
                    title={m('emoji.add')}
                    aria-label={m('emoji.add')}
                    onclick={() => {
                      onClose();
                      upload?.();
                    }}><span aria-hidden="true" class="iconify icon-[uil--plus]"></span></button
                  >
                {/if}
              </div>
              {@render grid(section.emojis, section.emojis === recent)}
            </div>
          {/each}
        {/if}
      </div>
      <div
        bind:this={strip}
        class="flex [scrollbar-width:none] overflow-x-auto overscroll-contain border-t border-text/10 pt-1"
      >
        {#each sections as section, index (section.name)}
          <button
            type="button"
            class="flex h-11 min-w-11 flex-1 cursor-pointer items-center justify-center rounded-lg text-xl hover:bg-surface-hover aria-[current=true]:bg-action/15 aria-[current=true]:ring-1 aria-[current=true]:ring-action aria-[current=true]:ring-inset compact-density:h-9 compact-density:min-w-8 compact-density:text-lg"
            aria-label={section.name}
            title={section.name}
            aria-current={!isSearching && index === active ? 'true' : undefined}
            onclick={(event) => jump(index, event.detail === 0)}>{section.icon}</button
          >
        {/each}
      </div>
      <div
        aria-hidden="true"
        class="hidden h-12 items-center gap-3 rounded-lg bg-surface px-3 in-data-[menu-presentation=sheet]:hidden compact-density:flex"
      >
        {#if shown}
          <span class="shrink-0 text-3xl">
            {#if shown.custom}
              <EmojiChoiceImage custom={shown.custom} name={shown.name} />
            {:else}
              {shown.emoji}
            {/if}
          </span>
          <bdi dir="ltr" class="truncate text-sm font-medium"
            >:{shown.custom ? shown.name : (emojiToName(shown.emoji) ?? shown.name)}:</bdi
          >
        {/if}
      </div>
    </div>
  </div>
</div>
