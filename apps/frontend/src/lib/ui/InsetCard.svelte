<!--
@component
A card built on the Inset Frame: a raised rim with an optional title and a
recessed body. Use it for titled groups of related content in panes and
sidebars, such as the sections of a profile. It follows the Depth preference
through the frame primitives. The title aligns with the body text.

```svelte
<InsetCard title="About">
  <p>Runs this server.</p>
</InsetCard>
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
    /** Optional heading on the rim, rendered as an `h3`. */
    title?: string;
    children: Snippet;
    class?: ClassValue;
    /** Extra classes for the recessed body, for example a different layout. */
    bodyClass?: ClassValue;
  } = $props();

  const titleId = $props.id();
</script>

<section
  {...attributes}
  class={['inset-card', className]}
  aria-labelledby={title ? titleId : undefined}
>
  {#if title}
    <h3 id={titleId} class="inset-card-title">{title}</h3>
  {/if}
  <div class={['inset-card-body', bodyClass]}>
    {@render children()}
  </div>
</section>
