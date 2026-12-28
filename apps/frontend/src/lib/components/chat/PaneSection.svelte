<!--
@component

A titled pane section can collapse. Untitled sections always show their content. It provides the shared
heading, full-width divider, item spacing, and disclosure behaviour used in room navigation,
profile details, call rosters, and room notices. Collection
transitions belong to the outer conditional block so an empty collapsed group
can slide out before its rows are removed.
-->
<script lang="ts" generics="T extends { id: string }">
  import type { Snippet } from 'svelte';
  import type { Attachment } from 'svelte/attachments';
  import { slide } from 'svelte/transition';
  import { COMPACT_MOTION_DURATION_MS, expoOutTransition } from '$lib/ui/motion';
  import { ScrollArea } from '$lib/ui';
  import PaneSectionHeader from './PaneSectionHeader.svelte';
  import { loadCollapsed, saveCollapsed } from './paneSectionCollapse';

  interface Props {
    /** Omit the label for an always-expanded section without a disclosure. */
    label?: string;
    /** Optional background utility, for example `bg-surface` or `bg-action/8`. */
    backgroundClass?: string;
    items: T[];
    item?: Snippet<[T]>;
    /** Free-form content stays mounted while collapsed so async rendering cannot interrupt expansion. */
    content?: Snippet;
    /** Cap the section height and let its free-form content scroll beneath the heading. */
    maxHeight?: string;
    /** Supplementary heading content aligned at the inline end, such as a date and action buttons. */
    headerActions?: Snippet;
    /** Optional content below the items, visible only while expanded. */
    footer?: Snippet;
    /** Whether to draw the full-width divider preceding this section. */
    separated?: boolean;
    /** Optional right-click/long-press behavior for the group header. */
    contextMenuTrigger?: Attachment<HTMLElement>;
    /** Remember a titled section's disclosure state on this device when supplied. */
    persistKey?: string;
    /** Collapsed state when no preference is stored. */
    defaultCollapsed?: boolean;
    /** Open a non-persistent section when attention is needed. The user can still fold it.
     * When the condition clears, restore the default. */
    autoExpand?: boolean;
    keepVisibleWhenCollapsed?: (item: T) => boolean;
    /** Optional stable selector for the disclosure button. */
    testid?: string;
  }

  let {
    label,
    backgroundClass,
    items,
    item,
    content,
    maxHeight,
    headerActions,
    footer,
    separated = false,
    contextMenuTrigger,
    persistKey,
    defaultCollapsed = false,
    autoExpand = false,
    keepVisibleWhenCollapsed,
    testid
  }: Props = $props();

  // An inline condition can rerun on refresh. Only a change in its result resets the fold.
  const needsAttention = $derived(autoExpand);
  let localCollapsed = $derived(needsAttention ? false : defaultCollapsed);
  const collapsed = $derived(
    !!label && (persistKey ? loadCollapsed(persistKey, defaultCollapsed) : localCollapsed)
  );
  const visibleItems = $derived(
    collapsed ? items.filter((entry) => keepVisibleWhenCollapsed?.(entry) ?? false) : items
  );

  /** Reveal the content when a link targets this section. */
  export function expand(): void {
    if (collapsed) toggle();
  }

  function toggle(): void {
    if (persistKey) saveCollapsed(persistKey, !collapsed);
    else localCollapsed = !collapsed;
  }
</script>

<section
  class={[backgroundClass, separated ? 'border-t border-border' : '']}
  data-testid="pane-section"
>
  <div class={['px-2 py-1.5', maxHeight && 'flex flex-col']} style:max-height={maxHeight}>
    {#if label}
      <PaneSectionHeader
        {label}
        {collapsed}
        ontoggle={toggle}
        {headerActions}
        {contextMenuTrigger}
        {testid}
      />
    {/if}

    {#if content}
      <div
        class={[
          'grid min-h-0 transition-[grid-template-rows] duration-180 ease-out motion-reduce:transition-none',
          collapsed ? 'grid-rows-[0fr]' : 'grid-rows-[1fr]'
        ]}
        inert={collapsed}
      >
        {#if maxHeight}
          <ScrollArea fill={false} role={label ? 'region' : 'group'} aria-label={label}>
            {@render content()}
          </ScrollArea>
        {:else}
          <div class="min-h-0 overflow-hidden">
            {@render content()}
          </div>
        {/if}
      </div>
    {/if}

    {#if visibleItems.length > 0}
      <div
        class="flex flex-col gap-0.5"
        transition:slide={expoOutTransition(COMPACT_MOTION_DURATION_MS)}
      >
        {#each visibleItems as entry (entry.id)}
          <div transition:slide={expoOutTransition(COMPACT_MOTION_DURATION_MS)}>
            {@render item?.(entry)}
          </div>
        {/each}
      </div>
    {/if}
    {#if !collapsed && footer}
      <div transition:slide={expoOutTransition(COMPACT_MOTION_DURATION_MS)}>
        {@render footer()}
      </div>
    {/if}
  </div>
</section>
