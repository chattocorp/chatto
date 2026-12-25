<!--
@component

Room Format. The selection stays local until the form submits. The owner shows
this panel only for a format that this client knows.
-->
<script lang="ts">
  import { RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';
  import { DraftField } from '$lib/components/settings/DraftField.svelte';
  import SettingsForm from '$lib/components/settings/SettingsForm.svelte';
  import type { AdminManagedRoom } from '$lib/api/adminRoomLayout';
  import { m } from '$lib/i18n/messages';
  import { Panel } from '$lib/ui';
  import { Select } from '$lib/ui/form';
  import type { RoomSettingsPatch } from './roomSettings';

  let {
    room,
    onSave
  }: {
    room: AdminManagedRoom;
    /** Saves a sparse patch. Resolves to true when the room accepted it. */
    onSave: (patch: RoomSettingsPatch) => Promise<boolean>;
  } = $props();

  const format = new DraftField(() => (room.format === RoomFormat.CALL ? 'call' : 'chat'));
  let form = $state<SettingsForm>();
  const title = $derived(m(room.isConversation ? 'room.conversation.format' : 'room.format.label'));
  const options = $derived([
    { value: 'chat', label: m('room.format.chat') },
    { value: 'call', label: m('room.format.call') }
  ]);

  /** Lets the page guard navigation without copying the section's draft state. */
  export function hasChanges(): boolean {
    return form?.hasChanges() ?? format.changed;
  }
</script>

<Panel
  {title}
  subtitle={m(
    room.isConversation ? 'room.conversation.format_description' : 'room.format.description'
  )}
  icon="iconify icon-[uil--setting]"
>
  <SettingsForm
    bind:this={form}
    changed={format.changed}
    onSave={() => onSave({ format: format.value === 'call' ? RoomFormat.CALL : RoomFormat.CHAT })}
    onDiscard={() => format.reset()}
  >
    {#snippet children(saving: boolean)}
      <Select
        id="room-format"
        label={title}
        labelHidden
        bind:value={format.value}
        disabled={saving}
        {options}
      />
    {/snippet}
  </SettingsForm>
</Panel>
