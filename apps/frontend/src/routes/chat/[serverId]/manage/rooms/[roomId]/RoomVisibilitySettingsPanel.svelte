<!--
@component

Visibility of a room. The checkbox edits a local draft until the form submits.
-->
<script lang="ts">
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import type { AdminManagedRoom } from '$lib/api/adminRoomLayout';
  import { Hint, Panel } from '$lib/ui';
  import { Checkbox } from '$lib/ui/form';
  import RoomSettingsForm from './RoomSettingsForm.svelte';
  import { m } from '$lib/i18n/messages';
  import type { RoomSettingsPatch } from './roomSettings';

  let {
    room,
    onSave
  }: {
    room: AdminManagedRoom;
    /** Saves a sparse patch. Resolves to true when the room accepted it. */
    onSave: (patch: RoomSettingsPatch) => Promise<boolean>;
  } = $props();

  const { store } = useServerScope();
  const canEnable = $derived.by(() => {
    const groups = store.roomList.roomGroups;
    // A move can reach the directory before the management query refreshes.
    // Rooms outside the directory still have a group on the management read.
    const group =
      groups.find((entry) => entry.roomIds.includes(room.id)) ??
      groups.find((entry) => entry.id === room.groupId);
    return group?.viewerCanManageGroup === true;
  });
  const original = $derived(room.isUniversal);
  const editable = $derived(original || canEnable);
  // Drop a pending enable when authority changes. A room manager can always disable.
  let universal = $derived(editable && original);
  let form = $state<RoomSettingsForm>();
  const changed = $derived(editable && universal !== original);

  /** Lets the page guard navigation without copying the section's draft state. */
  export function hasChanges(): boolean {
    return form?.hasChanges() ?? changed;
  }

  function discard(): void {
    universal = original;
  }
</script>

<Panel
  title={m('admin.rooms_admin.settings.visibility_title')}
  subtitle={room.isConversation ? undefined : m('admin.rooms_admin.settings.visibility_subtitle')}
  icon="iconify icon-[uil--eye]"
>
  {#if room.isPrivate}
    <p class="font-medium">
      {m(room.isConversation ? 'common.group_conversation' : 'room.create.private_label')}
    </p>
    <Hint
      >{m(room.isConversation ? 'room.conversation.permanence' : 'room.create.private_permanence')}
      {room.isConversation
        ? m('admin.rooms_admin.settings.conversation_access')
        : m('room.create.private_description')}</Hint
    >
  {:else}
    <RoomSettingsForm
      bind:this={form}
      {changed}
      disabled={!editable}
      onSave={() => onSave({ universal })}
      onDiscard={discard}
    >
      {#snippet children(saving: boolean)}
        <Checkbox
          id="room-settings-universal"
          bind:checked={universal}
          disabled={saving || !editable}
          label={m('admin.rooms_admin.universal_room')}
          description={editable
            ? m('admin.rooms_admin.settings.universal_description')
            : m('admin.rooms_admin.settings.universal_group_permission')}
        />
        <Hint>{m('admin.rooms_admin.settings.visibility_help')}</Hint>
      {/snippet}
    </RoomSettingsForm>
  {/if}
</Panel>
