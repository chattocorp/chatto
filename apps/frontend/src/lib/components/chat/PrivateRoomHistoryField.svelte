<!-- @component Explains the history boundary when admitting someone to a private room. -->
<script lang="ts">
  import { m } from '$lib/i18n/messages';
  import { Hint } from '$lib/ui';
  import { Checkbox } from '$lib/ui/form';

  let {
    id,
    includeHistory = $bindable(false),
    supported,
    canShareHistory,
    disabled = false
  }: {
    id: string;
    includeHistory?: boolean;
    supported: boolean;
    canShareHistory: boolean;
    disabled?: boolean;
  } = $props();
</script>

{#if !supported}
  <Hint>{m('room.history.upgrade_required')}</Hint>
{:else if canShareHistory}
  <Checkbox
    {id}
    bind:checked={includeHistory}
    {disabled}
    label={m('room.history.include')}
    description={m('room.history.include_description')}
  />
{:else}
  <Hint>{m('room.history.new_only')}</Hint>
{/if}
