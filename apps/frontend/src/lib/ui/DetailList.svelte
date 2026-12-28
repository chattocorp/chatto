<!--
@component

A list of read-only details: a muted label and its value. Put one `DetailItem`
in it for each detail. The list owns the text size, the gaps, and the columns.

Choose `layout` by content:

- `rows` (default): each value beside its label. Use it for a record that the
  user reads from top to bottom.
- `stacked`: each value below its label, in two columns. Use it for an overview
  of short facts. Set `class="sm:col-span-2"` on an item that needs the full
  width.

Both layouts show one column with each value below its label on narrow
viewports.

```svelte
<DetailList>
  <DetailItem label="ID" mono>{job.id}</DetailItem>
  <DetailItem label="Status"><JobStatusPill status={job.status} /></DetailItem>
</DetailList>
```

Use `InfoRow` for a fact with an icon, and `StatCard` for a number that users
compare.
-->
<script lang="ts">
  import type { Snippet } from 'svelte';

  let {
    layout = 'rows',
    children
  }: {
    layout?: 'rows' | 'stacked';
    /** `DetailItem` components. */
    children: Snippet;
  } = $props();
</script>

<dl
  class={[
    'grid gap-x-6 text-sm',
    layout === 'rows'
      ? 'items-baseline gap-y-3 sm:grid-cols-[max-content_minmax(0,1fr)] sm:*:contents'
      : 'gap-y-4 sm:grid-cols-2'
  ]}
>
  {@render children()}
</dl>
