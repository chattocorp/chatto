<!--
@component

One action in the Profile View's action row: a tile with an icon above a
short label. All actions in the row have equal weight and width; the row wraps
them into a grid when the sidebar is narrow. The visible label is the
accessible name. Takes the attributes of a button.
-->
<script lang="ts">
  import type { HTMLButtonAttributes } from 'svelte/elements';

  let {
    icon,
    label,
    class: className,
    ...attributes
  }: HTMLButtonAttributes & {
    /** Iconify utility class, for example `icon-[uil--at]`. */
    icon: string;
    /** Short visible label. */
    label: string;
  } = $props();
</script>

<button
  type="button"
  {...attributes}
  class={[
    'flex min-w-0 cursor-pointer flex-col items-center gap-1 tile tile-interactive px-1 py-2 select-none',
    'focus-visible:ring-2 focus-visible:ring-action/35 focus-visible:outline-none',
    className
  ]}
>
  <span class={['iconify text-xl', icon]} aria-hidden="true"></span>
  <span class="max-w-full truncate">{label}</span>
</button>
