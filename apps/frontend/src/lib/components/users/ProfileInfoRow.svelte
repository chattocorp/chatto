<!--
@component

One row of profile information: a muted icon beside its content, with the
icon aligned to the first line of text. It uses the layout of a menu entry
(`menu-entry-layout`), so profile facts align with the commands of the
Profile Card. Takes the attributes of a div.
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

<div {...attributes} class={['menu-entry-layout items-start', className]}>
  <span class="mt-0.5 menu-entry-leading text-muted" aria-hidden="true">
    <span class={['iconify', icon]} aria-hidden="true"></span>
  </span>
  <div class="min-w-0 flex-1">{@render children()}</div>
</div>
