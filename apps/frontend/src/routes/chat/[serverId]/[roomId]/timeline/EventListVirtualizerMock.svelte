<script module lang="ts">
  let scrollOffset = 700;
  let forcedRenderedIndex: number | null = null;
  let foundItemIndex = 0;

  export function setVirtualizerScrollOffset(offset: number) {
    scrollOffset = offset;
  }

  export function setVirtualizerForcedRenderedIndex(index: number | null) {
    forcedRenderedIndex = index;
  }

  /** Set the index that `findItemIndex` returns for every offset. */
  export function setVirtualizerFoundItemIndex(index: number) {
    foundItemIndex = index;
  }
</script>

<script lang="ts">
  import type { Snippet } from 'svelte';

  let {
    data,
    shift = false,
    onscroll,
    children
  }: {
    data: unknown[];
    shift?: boolean;
    onscroll?: (offset: number) => void;
    children: Snippet<[unknown]>;
  } = $props();

  let renderedIndex = $state<number | null>(forcedRenderedIndex);
  let scrollCalls = $state(0);
  let lastAlignment = $state('');
  let lastOffset = $state(0);
  // The timeline can reach the bottom through its native scroll container,
  // without issuing a virtualizer scrollToIndex command.
  let renderedItem = $derived(data[renderedIndex ?? data.length - 1]);
  let renderedKey = $derived(
    (renderedItem as { key?: string } | undefined)?.key ?? renderedIndex ?? 'empty'
  );

  export function scrollToIndex(index: number, options?: { align?: string; offset?: number }) {
    renderedIndex = forcedRenderedIndex ?? index;
    scrollCalls += 1;
    lastAlignment = options?.align ?? '';
    lastOffset = options?.offset ?? 0;
  }

  export function getScrollSize() {
    return 1_000;
  }

  export function getScrollOffset() {
    return scrollOffset;
  }

  export function getViewportSize() {
    return 300;
  }

  export function findItemIndex() {
    return foundItemIndex;
  }

  export function getItemOffset(index: number) {
    return index * 50;
  }
</script>

<output data-testid="virtualizer-scroll-index" onscroll={() => onscroll?.(scrollOffset)}
  >{renderedIndex ?? ''}</output
>
<output data-testid="virtualizer-shift">{String(shift)}</output>
<output data-testid="virtualizer-scroll-calls">{scrollCalls}</output>
<output data-testid="virtualizer-scroll-alignment">{lastAlignment}</output>
<output data-testid="virtualizer-scroll-offset">{lastOffset}</output>
<output data-testid="virtualizer-rendered-key" data-rendered-key={renderedKey}></output>
{#if renderedItem !== undefined}
  {#key renderedKey}
    {@render children(renderedItem)}
  {/key}
{/if}
