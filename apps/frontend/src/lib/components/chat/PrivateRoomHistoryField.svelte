<!-- @component Explains the history boundary when admitting someone to a private room. -->
<script lang="ts">
  import { m } from '$lib/i18n/messages';
  import { Hint } from '$lib/ui';
  import { Checkbox } from '$lib/ui/form';

  let {
    id,
    invitation = false,
    includeHistory = $bindable(false),
    supported,
    canShareHistory,
    disabled = false
  }: {
    id: string;
    invitation?: boolean;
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
    description={invitation
      ? m('room.history.invitation_description')
      : m('room.history.include_description')}
  />
{:else}
  <Hint>{invitation ? m('room.history.invitation_only') : m('room.history.new_only')}</Hint>
{/if}
