<!--
@component

One static row of profile information: a muted leading icon, or custom leading
content such as an emoji, beside its content. It is built like a menu entry
(`menu-entry-layout` with `MenuEntryContent`), so profile facts align with
the commands of the Profile Card. Takes the attributes of a div.
-->
<script lang="ts">
  import type { Snippet } from 'svelte';
  import type { HTMLAttributes } from 'svelte/elements';
  import { MenuEntryContent } from '$lib/ui';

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
