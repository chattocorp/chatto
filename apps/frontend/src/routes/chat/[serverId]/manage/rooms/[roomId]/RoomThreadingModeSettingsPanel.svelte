<!--
@component

Threading Mode of a room. Selecting a mode edits a draft until the form submits.
A Forum room always uses Required threading, so the panel shows that mode
without a choice (FDR-070).
-->
<script lang="ts">
  import { DraftField } from '$lib/components/settings/DraftField.svelte';
  import type { AdminManagedRoom } from '$lib/api/adminRoomLayout';
  import { ChoiceGroup, Hint, Panel } from '$lib/ui';
  import SettingsForm from '$lib/components/settings/SettingsForm.svelte';
  import { m } from '$lib/i18n/messages';
  import { RoomThreadingMode } from '@chatto/client/util/roomThreading';
  import { threadingModeLabel } from '$lib/roomThreadingMode';
  import type { RoomSettingsPatch } from './roomSettings';

  let {
    room,
    forum = false,
    onSave
  }: {
    room: AdminManagedRoom;
    /** The room is a Forum room: Threading Mode stays Required. */
    forum?: boolean;
    /** Saves a sparse patch. Resolves to true when the room accepted it. */
    onSave: (patch: RoomSettingsPatch) => Promise<boolean>;
  } = $props();

  const mode = new DraftField(() => room.threadingMode);
  let form = $state<SettingsForm>();

  /** Lets the page guard navigation without copying the section's draft state. */
  export function hasChanges(): boolean {
    return form?.hasChanges() ?? mode.changed;
  }

  const options = $derived([
    {
      value: RoomThreadingMode.REQUIRED,
      label: threadingModeLabel(RoomThreadingMode.REQUIRED),
      description: m('admin.rooms_admin.threading_mode_required_description')
    },
    {
      value: RoomThreadingMode.ENCOURAGED,
      label: threadingModeLabel(RoomThreadingMode.ENCOURAGED),
      description: m('admin.rooms_admin.threading_mode_encouraged_description')
    },
    {
      value: RoomThreadingMode.ENABLED,
      label: threadingModeLabel(RoomThreadingMode.ENABLED),
      description: m('admin.rooms_admin.threading_mode_enabled_description')
    },
    {
      value: RoomThreadingMode.DISABLED,
      label: threadingModeLabel(RoomThreadingMode.DISABLED),
      description: m('admin.rooms_admin.threading_mode_disabled_description')
    }
  ]);
</script>

<Panel
  title={m('admin.rooms_admin.settings.threading_title')}
  subtitle={room.isConversation ? undefined : m('admin.rooms_admin.settings.threading_subtitle')}
  icon="iconify icon-[uil--comments-alt]"
>
  <SettingsForm
    bind:this={form}
    changed={mode.changed}
    onSave={() => onSave({ threadingMode: mode.value })}
    onDiscard={() => mode.reset()}
  >
    {#snippet children(saving: boolean)}
      <ChoiceGroup
        label={m('admin.rooms_admin.settings.threading_title')}
        {options}
        value={mode.value}
        disabled={saving || forum}
        onchange={(value) => (mode.value = value)}
      />
      <Hint
        >{m(
          forum
            ? 'room.forum.threading_locked'
            : room.isConversation
              ? 'room.conversation.threading_help'
              : 'admin.rooms_admin.settings.threading_help'
        )}</Hint
      >
    {/snippet}
  </SettingsForm>
</Panel>
