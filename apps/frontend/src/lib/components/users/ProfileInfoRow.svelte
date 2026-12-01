<!--
@component

One row of profile information in the Profile View: a muted icon beside its
content, with the icon aligned to the first line of text. Rows in a section
share the same icon width, so their text aligns. Takes the attributes of a div.
-->
<script lang="ts">
  import type { Snippet } from 'svelte';
  import type { HTMLAttributes } from 'svelte/elements';

  let {
    icon,
    children,
    class: className,
    ...attributes
  }: HTMLAttributes<HTMLDivElement> & {
    /** Iconify utility class, for example `icon-[uil--clock-three]`. */
    icon: string;
    children: Snippet;
  } = $props();
</script>

<div {...attributes} class={['flex items-start gap-2', className]}>
  <span class="mt-0.5 sidebar-icon text-muted" aria-hidden="true">
    <span class={['iconify', icon]} aria-hidden="true"></span>
  </span>
  <div class="min-w-0 flex-1">{@render children()}</div>
</div>
