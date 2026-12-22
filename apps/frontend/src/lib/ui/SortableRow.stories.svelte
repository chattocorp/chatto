<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import { fn } from 'storybook/test';
  import SortableRow from './SortableRow.svelte';
  const { Story } = defineMeta({ title: 'UI/Lists and data/SortableRow', tags: ['autodocs'] });
</script>

<script lang="ts">
  const onqueue = fn();
  let items = $state([
    { id: '1', name: 'General', description: 'Community chat', pill: 'Universal' },
    { id: '2', name: 'Design', description: 'Share your work' },
    { id: '3', name: 'Docs', description: 'https://example.org', url: true }
  ]);
  async function move(item: { id: string }, before?: { id: string }) {
    const row = items.find((r) => r.id === item.id)!;
    const next = items.filter((r) => r !== row);
    next.splice(before ? next.findIndex((r) => r.id === before.id) : next.length, 0, row);
    items = next;
  }
</script>

<Story name="Rooms and links" asChild
  ><SortableRow label="Rooms and links" {items} {move} {onqueue} /></Story
>
