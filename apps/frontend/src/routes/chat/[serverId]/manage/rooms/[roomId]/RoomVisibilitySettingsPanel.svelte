<!--
@component

Visibility of a room. Each checkbox edits a local draft until the form submits.
-->
<script lang="ts">
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import type { AdminManagedRoom } from '$lib/api/adminRoomLayout';
  import { Hint, Panel } from '$lib/ui';
  import { Checkbox } from '$lib/ui/form';
  import SettingsForm from '$lib/components/settings/SettingsForm.svelte';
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
  const editable = $derived(store.permissions.loaded && store.permissions.canManageServer);
  const original = $derived(room.isUniversal);
  const originalDefault = $derived(room.defaultRoom);
  // Drop the draft on permission loss and keep showing the saved value.
  let draft = $derived(editable ? original : undefined);
  const universal = $derived(draft ?? original);
  let defaultDraft = $derived(editable ? originalDefault : undefined);
  const defaultRoom = $derived(defaultDraft ?? originalDefault);
  let form = $state<SettingsForm>();
  const changed = $derived(
    editable && (universal !== original || (!universal && defaultRoom !== originalDefault))
  );

  /** Lets the page guard navigation without copying the section's draft state. */
  export function hasChanges(): boolean {
    return form?.hasChanges() ?? changed;
  }

  function discard(): void {
    draft = original;
    defaultDraft = originalDefault;
  }
</script>

<Panel
  topEdge={room.isPrivate ? 'text' : 'solid'}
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
    <SettingsForm
      bind:this={form}
      {changed}
      disabled={!editable}
      onSave={() =>
        onSave({
          ...(universal !== original && { universal }),
          ...(!universal && defaultRoom !== originalDefault && { defaultRoom })
        })}
      onDiscard={discard}
    >
      {#snippet children(saving: boolean)}
        <Checkbox
          id="room-settings-universal"
          bind:checked={() => universal, (value) => (draft = value)}
          disabled={saving || !editable}
          label={m('admin.rooms_admin.universal_room')}
          description={editable
            ? m('admin.rooms_admin.settings.universal_description')
            : m('admin.rooms_admin.settings.universal_server_permission')}
        />
        {#if defaultRoom !== undefined && !universal}
          <Checkbox
            id="room-settings-default"
            bind:checked={() => defaultRoom ?? false, (value) => (defaultDraft = value)}
            disabled={saving || !editable}
            label={m('admin.rooms_admin.settings.default_room')}
            description={editable
              ? m('admin.rooms_admin.settings.default_description')
              : m('admin.rooms_admin.settings.universal_server_permission')}
          />
        {/if}
        <Hint>{m('admin.rooms_admin.settings.visibility_help')}</Hint>
      {/snippet}
    </SettingsForm>
  {/if}
</Panel>
