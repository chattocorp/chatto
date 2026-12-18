<!--
@component

The inside of a menu entry: an optional leading icon or custom leading
content in a muted colour, the label, and optional trailing content. The
leading content sticks to the first line of the label. Render it inside an
element with
`menu-entry-layout` (a `MenuItem`, or a static row such as a profile fact), so
that commands and static rows share one geometry.
-->
<script lang="ts">
  import type { Snippet } from 'svelte';

  let {
    icon,
    mirrorIconInRtl = false,
    sheet = false,
    mutedLeading = true,
    leading,
    trailing,
    children
  }: {
    /** Iconify utility class, for example `icon-[uil--copy]`. */
    icon?: string;
    mirrorIconInRtl?: boolean;
    /** Use the spacing of a menu shown as a bottom sheet. */
    sheet?: boolean;
    /**
     * Mute the leading icon, so the label carries the emphasis. Pass false when
     * the entry's tone colours the icon too, such as a danger command.
     */
    mutedLeading?: boolean;
    /** Custom leading content, such as an emoji, when there is no `icon`. */
    leading?: Snippet;
    trailing?: Snippet;
    children: Snippet;
  } = $props();

  const leadingClasses = $derived([
    'menu-entry-leading',
    'self-start',
    sheet ? 'menu-entry-leading-sheet' : 'menu-entry-leading-floating',
    mutedLeading && 'text-muted'
  ]);
</script>

{#if icon}
  <span
    class={['iconify', leadingClasses, icon, mirrorIconInRtl && 'rtl:-scale-x-100']}
    aria-hidden="true"
  ></span>
{:else if leading}
  <span class={leadingClasses} aria-hidden="true">{@render leading()}</span>
{/if}
<span class="min-w-0 flex-1">{@render children()}</span>
{#if trailing}
  <span class="ms-auto flex shrink-0 items-center" aria-hidden="true">{@render trailing()}</span>
{/if}
