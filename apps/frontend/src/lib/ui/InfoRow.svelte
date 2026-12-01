<!--
@component

A static row of information: a muted leading icon, or custom leading content
such as an emoji, beside its text. It has the geometry of a menu entry
(`menu-entry-layout` with `MenuEntryContent`), so information rows and
commands line up when they appear together, as in a profile. Use `MenuItem`
for a row that does something. Group rows in an `info-row-list`. Takes the
attributes of a div.
-->
<script lang="ts">
  import type { Snippet } from 'svelte';
  import type { HTMLAttributes } from 'svelte/elements';
  import MenuEntryContent from './MenuEntryContent.svelte';

  let {
    icon,
    leading,
    children,
    class: className,
    ...attributes
  }: HTMLAttributes<HTMLDivElement> & {
    /** Iconify utility class, for example `icon-[uil--clock-three]`. */
    icon?: string;
    /** Custom leading content, such as an emoji, when there is no `icon`. */
    leading?: Snippet;
    children: Snippet;
  } = $props();
</script>

<div {...attributes} class={['menu-entry-layout', className]}>
  {#if icon}
    <!-- Muted like a secondary glyph; the label keeps the text colour. -->
    <MenuEntryContent icon={[icon, 'text-muted'].join(' ')}>{@render children()}</MenuEntryContent>
  {:else}
    <MenuEntryContent {leading}>{@render children()}</MenuEntryContent>
  {/if}
</div>
