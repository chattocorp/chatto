<!--
@component
A titled group of related content in a pane or sidebar, such as a section of a
profile. The title sits above the card. The card body has a fixed icon column:
pass `icon` for a card with one block of content, or put `SectionCardRow`
elements in the card for several rows. Content that is not a row spans both
columns with `col-span-2`. The card uses the tile fill and corners with a
bevel that follows the Depth preference and no gradient.

```svelte
<SectionCard title="About" icon="icon-[uil--user]">
  <p>Runs this server.</p>
</SectionCard>
```
-->
<script lang="ts">
  import type { Snippet } from 'svelte';
  import type { ClassValue, HTMLAttributes } from 'svelte/elements';
  import SectionCardRow from './SectionCardRow.svelte';

  let {
    title,
    icon,
    children,
    class: className,
    bodyClass,
    ...attributes
  }: Omit<HTMLAttributes<HTMLElement>, 'class' | 'title'> & {
    /** Optional heading above the card, rendered as an `h3`. */
    title?: string;
    /** Icon for a single block of content. Omit it when the card holds rows. */
    icon?: string;
    children: Snippet;
    class?: ClassValue;
    /** Extra classes for the card body. */
    bodyClass?: ClassValue;
  } = $props();

  const titleId = $props.id();
</script>

<section
  {...attributes}
  class={['flex flex-col gap-2', className]}
  aria-labelledby={title ? titleId : undefined}
>
  {#if title}
    <h3 id={titleId} class="section-card-title">{title}</h3>
  {/if}
  <div class={['section-card-grid section-card p-3', bodyClass]}>
    {#if icon}
      <SectionCardRow {icon}>{@render children()}</SectionCardRow>
    {:else}
      {@render children()}
    {/if}
  </div>
</section>
