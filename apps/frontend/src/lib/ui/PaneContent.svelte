<!-- @component
Owns page width, scrolling, and responsive section layout. Below 768px,
the padded column has a 16px gutter and its Panel sections extend to the page edges.
-->
<script lang="ts">
  import type { Snippet } from 'svelte';
  import ScrollFader from './ScrollFader.svelte';

  let {
    children,
    edgeToEdge = false,
    fillHeight = false,
    wide = false,
    fluid = false,
    scrollContainer = $bindable<HTMLDivElement | undefined>()
  }: {
    children: Snippet;
    /** Remove padding when rows supply their own gutters. The page width still applies. */
    edgeToEdge?: boolean;
    /** Let a single primary child consume the available page height. */
    fillHeight?: boolean;
    /** Allow `max-w-pane-wide` for browsing grids, such as the room directory. */
    wide?: boolean;
    /** Let a responsive browsing grid use the complete available pane width. */
    fluid?: boolean;
    scrollContainer?: HTMLDivElement;
  } = $props();
</script>

<ScrollFader top bottom bind:scrollEl={scrollContainer}>
  <!-- A zero-length basis keeps tall children bounded inside the min-height content wrapper. -->
  <div
    data-page-reveal
    data-pane-content={fluid ? 'fluid' : wide ? 'wide' : undefined}
    class={[
      'w-full',
      !edgeToEdge && 'pane-content p-4 md:p-6',
      fluid ? 'max-w-none' : wide ? 'max-w-pane-wide' : 'max-w-pane',
      fillHeight && 'flex min-h-0 flex-1 basis-0 flex-col'
    ]}
  >
    {@render children()}
  </div>
</ScrollFader>
