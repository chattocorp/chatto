<!--
@component

Position the heading inside a relative table cell so long labels cannot
increase the row height. Supply a single element with the full label and
a title. Truncate that element so buttons and links keep their focus ring.
-->
<script lang="ts">
  import type { Snippet } from 'svelte';
  import type { ClassValue } from 'svelte/elements';

  let {
    children,
    class: className,
    title
  }: {
    children: Snippet;
    class?: ClassValue;
    title?: string;
  } = $props();
</script>

<span
  class={[
    'absolute inset-0 flex rotate-180 items-center p-[inherit] text-sm whitespace-nowrap [writing-mode:vertical-rl] *:truncate rtl:justify-end',
    className
  ]}
  {title}
>
  {@render children()}
</span>
