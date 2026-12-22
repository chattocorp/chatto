<!--
@component

One label and value in a `DetailList`. Long values wrap; put the value in a
`block truncate` element with a `title` to keep it on one line.
-->
<script lang="ts">
  import type { Snippet } from 'svelte';
  import type { ClassValue } from 'svelte/elements';

  let {
    label,
    mono = false,
    class: className,
    children
  }: {
    label: string;
    /** Show the value in the monospace font. Use it for IDs and other technical values. */
    mono?: boolean;
    /** Grid classes for the item, such as `sm:col-span-2`. */
    class?: ClassValue;
    /** The value. */
    children: Snippet;
  } = $props();
</script>

<div class={['flex min-w-0 flex-col gap-0.5', className]}>
  <dt class="text-muted">{label}</dt>
  <dd class={['min-w-0 wrap-anywhere', mono && 'font-mono']}>{@render children()}</dd>
</div>
