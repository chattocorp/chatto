<!--
@component

Full emoji picker with search and categories.
Pure content component — rendered inside a ContextMenu by the parent.
Uses the same section styling as MessageActionMenu (rounded-md bg-background sections).

**Props:**
- `serverId` - The active server. Used to scope the per-server "Recently used" list.
- `mode` - Insert a shortcode, send a reaction name and ID, or limit choices to Unicode.
- `onSelect` - Callback when an emoji is selected
- `onClose` - Callback to dismiss the picker (Escape key)
-->
<script lang="ts">
  import { hasEmojiUpload, useEmojiUpload } from './emojiUpload';
  const upload = hasEmojiUpload() ? useEmojiUpload() : undefined;
  import {
    customChoices,
    recentChoices,
    usePickerSource,
    type PickerSource
  } from '$lib/emojiChoices';
  import type { EmojiResult } from '$lib/emoji';
  import EmojiChoiceImage from './EmojiChoiceImage.svelte';
  import { tick } from 'svelte';
  import { emojiToneBase } from '$lib/emojiTones';
  import { m } from '$lib/i18n/messages';
  import { searchEmojis, EMOJI_BY_CATEGORY, emojiWithTone } from '$lib/emoji';
  import { emojiPreferences } from '$lib/state/emojiPreferences.svelte';
  import EmojiToneSelector from './EmojiToneSelector.svelte';
  import { shouldAutoFocus } from '$lib/utils/shouldAutoFocus';
  import { getRecentEmojis } from '$lib/state/recentEmojis.svelte';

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

  function focusSearchInput(node: HTMLInputElement) {
    if (shouldAutoFocus()) queueMicrotask(() => node.focus());
  }

  function handleKeydown(e: KeyboardEvent) {
    if (e.key === 'Escape') {
      if (qualifying) {
        e.preventDefault();
        e.stopPropagation();
        backToResults();
        return;
      }
      if (query) {
        query = '';
        e.stopPropagation();
      } else {
        onClose();
      }
    }
  }

  function selectEmoji(emoji: string) {
    recentStore.record(emoji);
    onSelect(emoji);
  }

  function selectCustom(entry: EmojiResult) {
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
    if (baseName) {
      returnFocus = button;
      qualifying = baseName;
    } else {
      selectEmoji(entry.emoji);
    }
  }
</script>

{#snippet grid(entries: EmojiResult[], isRecent = false)}
  <div class="grid grid-cols-[repeat(auto-fill,minmax(44px,1fr))] compact-density:grid-cols-8">
    {#each entries as entry (entry.name)}
      <button
        type="button"
        class="flex min-h-11 cursor-pointer items-center justify-center rounded text-xl hover:bg-surface-hover active:bg-surface-hover compact-density:min-h-8 compact-density:text-base"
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
  class="flex w-88 max-w-full flex-col gap-2 in-data-[menu-presentation=sheet]:w-full compact-density:w-72 compact-density:gap-1"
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
    <!-- Search section -->
    <div class="menu-section p-2 compact-density:p-1">
      <input
        {@attach focusSearchInput}
        bind:value={query}
        type="text"
        placeholder={m('emoji.search_placeholder')}
        aria-label={m('emoji.search_placeholder')}
        class="w-full rounded bg-surface px-3 py-2.5 text-base outline-none placeholder:text-muted compact-density:px-2.5 compact-density:py-1.5 compact-density:text-sm"
      />
    </div>

    <!-- Emoji grid section -->
    <div class="menu-section p-2 compact-density:p-1">
      <!-- Emoji grid -->
      <div class="max-h-[min(50vh,18rem)] overflow-y-auto">
        {#if isSearching}
          {#if searchResults.length === 0}
            <div class="py-6 text-center text-sm text-muted">{m('emoji.no_results')}</div>
          {:else}
            {@render grid(searchResults)}
          {/if}
        {:else}
          {#if recent.length > 0}
            <div
              class="mt-1 mb-1 px-1 text-sm font-medium text-muted compact-density:mt-0 compact-density:mb-0.5 compact-density:px-0 compact-density:text-xs"
            >
              {m('emoji.recently_used')}
            </div>
            {@render grid(recent, true)}
          {/if}
          {#if custom.length || canUpload}
            <div
              class="mt-1 mb-1 px-1 text-sm font-medium text-muted compact-density:mt-0 compact-density:mb-0.5 compact-density:px-0 compact-density:text-xs"
            >
              <div class="flex items-center justify-between">
                {m('emoji.custom')}
                {#if canUpload}<button
                    type="button"
                    class="flex size-9 cursor-pointer items-center justify-center rounded hover:bg-surface-hover"
                    title={m('emoji.add')}
                    aria-label={m('emoji.add')}
                    onclick={() => {
                      onClose();
                      upload?.();
                    }}><span aria-hidden="true" class="iconify icon-[uil--plus]"></span></button
                  >{/if}
              </div>
            </div>
            {@render grid(custom)}
          {/if}
          {#each categories as cat (cat.name)}
            <div
              class="mt-3 mb-1 px-1 text-sm font-medium text-muted compact-density:mt-1 compact-density:mb-0.5 compact-density:px-0 compact-density:text-xs"
            >
              {cat.name}
            </div>
            <div
              class="grid grid-cols-[repeat(auto-fill,minmax(44px,1fr))] compact-density:grid-cols-8"
            >
              {#each cat.emojis as entry (entry.name)}
                <button
                  type="button"
                  class="flex min-h-11 cursor-pointer items-center justify-center rounded text-xl hover:bg-surface-hover active:bg-surface-hover compact-density:min-h-8 compact-density:text-base"
                  onclick={(event) => chooseEmoji(entry, event.currentTarget)}
                  title={entry.name}
                >
                  {entry.emoji}
                </button>
              {/each}
            </div>
          {/each}
        {/if}
      </div>
    </div>
  </div>
</div>
