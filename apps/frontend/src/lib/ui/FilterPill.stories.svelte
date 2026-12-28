<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import FilterPill from './FilterPill.svelte';

  const { Story } = defineMeta({
    title: 'UI/Actions/FilterPill',
    component: FilterPill,
    tags: ['autodocs']
  });
</script>

<script lang="ts">
  const tones = ['success', 'action', 'neutral'] as const;
  let selected = $state<string | undefined>('success');
</script>

<Story name="Toggle a filter" asChild>
  <div class="flex flex-wrap gap-2">
    {#each tones as tone (tone)}
      <FilterPill
        {tone}
        label={tone}
        selected={selected === tone}
        onclick={() => (selected = selected === tone ? undefined : tone)}
      />
    {/each}
  </div>
</Story>
