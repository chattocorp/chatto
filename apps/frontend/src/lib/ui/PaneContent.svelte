<!-- @component
Owns page width, scrolling, and responsive section layout. Below 768px,
the padded column has a 16px gutter and its Panel sections extend to the page edges.
-->
<script lang="ts">
  import type { Snippet } from 'svelte';
  import ScrollFader from './ScrollFader.svelte';

  let {
    children,
    edgeToEdge,
    fillHeight = false,
    wide = false,
    fluid = false,
    scrollContainer = $bindable<HTMLDivElement | undefined>()
  }: {
    children: Snippet;
    /**
     * Content with its own gutters, after the padded column in the same scroll area.
     * Nested panels keep their frames on phones so they stay inside the section gutters.
     */
    edgeToEdge?: Snippet;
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
      'pane-content w-full p-4 md:p-6',
      fluid ? 'max-w-none' : wide ? 'max-w-pane-wide' : 'max-w-pane',
      fillHeight && 'flex min-h-0 flex-1 basis-0 flex-col'
    ]}
  >
    {@render children()}
  </div>
  {@render edgeToEdge?.()}
</ScrollFader>
