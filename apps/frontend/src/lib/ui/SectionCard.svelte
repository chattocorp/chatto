<!--
@component
A titled group of related content in a pane or sidebar, such as a section of a
profile. The title sits above the card and aligns with the card text. The card
uses the tile fill and corners with the quiet raised finish of the user card:
flat at Flat depth, with a soft bevel that strengthens at higher levels.

```svelte
<SectionCard title="About">
  <p>Runs this server.</p>
</SectionCard>
```
-->
<script lang="ts">
  import type { Snippet } from 'svelte';
  import type { ClassValue, HTMLAttributes } from 'svelte/elements';

  let {
    title,
    children,
    class: className,
    bodyClass,
    ...attributes
  }: Omit<HTMLAttributes<HTMLElement>, 'class' | 'title'> & {
    /** Optional heading above the card, rendered as an `h3`. */
    title?: string;
    children: Snippet;
    class?: ClassValue;
    /** Extra classes for the card body, for example a different layout. */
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
  <div class={['section-card p-3', bodyClass]}>
    {@render children()}
  </div>
</section>
