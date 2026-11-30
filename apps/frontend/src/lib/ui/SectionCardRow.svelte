<!--
@component
One row of a Section Card: an icon in the card's icon column and content
beside it. All rows of a card share the icon column, so icons and text align.
Use it inside `SectionCard` without its `icon` prop, or inside a nested block
with the `section-card-grid` utility.

```svelte
<SectionCard title="Details">
  <SectionCardRow icon="icon-[uil--clock-three]">09:28 local time</SectionCardRow>
  <SectionCardRow icon="icon-[uil--calendar-alt]">Member since 30 Nov 2026</SectionCardRow>
</SectionCard>
```
-->
<script lang="ts">
  import type { Snippet } from 'svelte';
  import type { ClassValue, HTMLAttributes } from 'svelte/elements';

  let {
    icon,
    iconClass,
    children,
    class: className,
    ...attributes
  }: Omit<HTMLAttributes<HTMLDivElement>, 'class'> & {
    /** Iconify utility class, for example `icon-[uil--user]`. Decorative. */
    icon: string;
    /** Extra classes for the icon, for example a colour. */
    iconClass?: ClassValue;
    children: Snippet;
    class?: ClassValue;
  } = $props();
</script>

<div {...attributes} class={['section-card-row', className]}>
  <span class={['section-card-icon', iconClass]} aria-hidden="true">
    <span class={['iconify', icon]} aria-hidden="true"></span>
  </span>
  <div class="min-w-0">{@render children()}</div>
</div>
