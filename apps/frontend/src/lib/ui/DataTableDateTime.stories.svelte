<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import DataTableDateTime from './DataTableDateTime.svelte';

  const { Story } = defineMeta({
    title: 'UI/Lists and data/DataTableDateTime',
    component: DataTableDateTime,
    args: {
      value: '2026-12-21T11:50:00Z',
      settings: { effectiveTimezone: 'UTC', effectiveHour12: false }
    }
  });
</script>

<Story name="Default" />
