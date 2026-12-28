<!-- @component Name and description of a room group. Edits stay local until the form submits. -->
<script lang="ts">
  import { DraftField } from '$lib/components/settings/DraftField.svelte';
  import SettingsForm from '$lib/components/settings/SettingsForm.svelte';
  import type { AdminRoomGroup } from '$lib/api/adminRoomLayout';
  import { Panel } from '$lib/ui';
  import { TextArea, TextInput } from '$lib/ui/form';
  import { buildRoomGroupSettingsUpdate } from './roomGroupSettings';
  import { m } from '$lib/i18n/messages';

  let {
    group,
    onSave
  }: {
    group: AdminRoomGroup;
    /** Returns true after the accepted response, while the page still shows this group. */
    onSave: (update: ReturnType<typeof buildRoomGroupSettingsUpdate>) => Promise<boolean>;
  } = $props();

  // The parent keys this editor by group identity.
  const name = new DraftField(() => group.name);
  const description = new DraftField(() => group.description ?? '');
  let form = $state<SettingsForm>();

  /** Includes edits that only add spaces, so Discard can remove them. */
  const edited = $derived(name.changed || description.changed);
  const canSave = $derived(
    !!name.value.trim() &&
      (name.value.trim() !== name.original || description.value.trim() !== description.original)
  );

  /** Reports the live draft state to the section's navigation guard. */
  export function hasChanges(): boolean {
    return form?.hasChanges() ?? edited;
  }

  function discard(): void {
    name.reset();
    description.reset();
  }

  function save(): Promise<boolean> {
    return onSave(
      buildRoomGroupSettingsUpdate(
        group.id,
        { name: name.value, description: description.value },
        { name: name.original, description: description.original }
      )
    );
  }
</script>

<Panel
  topEdge="text"
  title={m('admin.rooms_admin.settings.name_title')}
  icon="iconify icon-[uil--edit]"
>
  <SettingsForm
    bind:this={form}
    changed={edited}
    disabled={!canSave}
    onSave={save}
    onDiscard={discard}
  >
    {#snippet children(saving: boolean)}
      <TextInput
        id="room-group-settings-name"
        label={m('room.management.group_name')}
        bind:value={name.value}
        required
        maxlength={80}
        disabled={saving}
      />
      <TextArea
        id="room-group-settings-description"
        label={m('rbac.role_form.description')}
        bind:value={description.value}
        rows={3}
        maxlength={500}
        disabled={saving}
      />
    {/snippet}
  </SettingsForm>
</Panel>
