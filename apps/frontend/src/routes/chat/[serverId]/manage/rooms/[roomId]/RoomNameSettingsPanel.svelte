<!--
@component

Name and description of a room. The fields change together, so they submit as
one form with Save and Discard actions. A successful save resets only this form.
-->
<script lang="ts">
  import { DraftField } from '$lib/components/settings/DraftField.svelte';
  import type { AdminManagedRoom } from '$lib/api/adminRoomLayout';
  import { useServerScope } from '$lib/state/servers/scope.svelte';
  import { Hint, Panel } from '$lib/ui';
  import { TextArea, TextInput } from '$lib/ui/form';
  import SettingsForm from '$lib/components/settings/SettingsForm.svelte';
  import {
    hasDuplicateRoomName,
    normalizeRoomName,
    roomNameValidationError
  } from '@chatto/client/util/roomName';
  import { m } from '$lib/i18n/messages';
  import { buildRoomDetailsPatch, type RoomSettingsPatch } from './roomSettings';

  let {
    room,
    onSave
  }: {
    room: AdminManagedRoom;
    /** Saves a sparse patch. Resolves to true when the room accepted it. */
    onSave: (patch: RoomSettingsPatch) => Promise<boolean>;
  } = $props();

  const scope = useServerScope();
  const name = new DraftField(() => room.name);
  const description = new DraftField(() => room.description ?? '');
  let form = $state<SettingsForm>();

  const normalizedName = $derived(normalizeRoomName(name.value));
  const trimmedDescription = $derived(description.value.trim());
  /** A private room can have no name; its members then name it. */
  const nameOptional = $derived(room.isPrivate === true);
  const nameMissing = $derived(!nameOptional && !name.value.trim());
  const nameError = $derived.by(() => {
    if (!name.value) return undefined;
    if (name.value.trim() === '') {
      return nameOptional ? undefined : m('admin.rooms_admin.room_name_empty');
    }
    if (name.value !== name.value.trim()) return m('admin.rooms_admin.room_name_trim');
    const validationError = roomNameValidationError(normalizedName, { private: nameOptional });
    if (validationError === 'empty') return m('admin.rooms_admin.room_name_empty');
    if (validationError === 'too_long') {
      return m('room.management.room_name_too_long');
    }
    if (validationError === 'invalid') return m('room.management.room_name_invalid');
    return undefined;
  });
  const changed = $derived(
    normalizedName !== name.original || trimmedDescription !== description.original
  );

  /** Includes unnormalised input so navigation and Discard also protect invalid drafts. */
  const edited = $derived(name.changed || description.changed);

  /** Lets the page guard navigation without copying the section's draft state. */
  export function hasChanges(): boolean {
    return form?.hasChanges() ?? edited;
  }

  function discard(): void {
    name.reset();
    description.reset();
  }

  function save(): Promise<boolean> {
    return onSave(
      buildRoomDetailsPatch(
        { name: name.value, description: description.value },
        { name: name.original, description: description.original }
      )
    );
  }
</script>

<Panel
  title={room.isConversation
    ? m('room.information.description')
    : m('admin.rooms_admin.settings.name_title')}
  subtitle={room.isConversation ? undefined : m('admin.rooms_admin.settings.name_subtitle')}
  icon="iconify icon-[uil--edit]"
>
  <SettingsForm
    bind:this={form}
    changed={edited}
    disabled={nameMissing || !!nameError || !changed}
    onSave={save}
    onDiscard={discard}
  >
    {#snippet children(saving: boolean)}
      {#if !room.isConversation}
        <TextInput
          id="room-settings-name"
          label={m('rbac.role_form.name')}
          bind:value={name.value}
          required={!nameOptional}
          disabled={saving}
          error={nameError}
        />
        {#if !nameError && normalizedName !== name.original && hasDuplicateRoomName( scope.store.roomList, normalizedName, { roomId: room.id } )}
          <Hint tone="warning">{m('room.create.duplicate_name')}</Hint>
        {/if}
      {/if}
      <TextArea
        id="room-settings-description"
        label={m('rbac.role_form.description')}
        bind:value={description.value}
        rows={3}
        disabled={saving}
        placeholder={room.isConversation
          ? undefined
          : m('admin.rooms_admin.room_description_placeholder')}
      />
    {/snippet}
  </SettingsForm>
</Panel>
