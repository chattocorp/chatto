<!--
@component

Room Format. The selection stays local until the form submits. The owner shows
this panel only for a format that this client knows. A change to Forum needs a
confirmation, because it changes how the room shows its messages (FDR-070).
-->
<script lang="ts">
  import { RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';
  import { DraftField } from '$lib/components/settings/DraftField.svelte';
  import SettingsForm from '$lib/components/settings/SettingsForm.svelte';
  import type { AdminManagedRoom } from '$lib/api/adminRoomLayout';
  import { m } from '$lib/i18n/messages';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { ConfirmDialog, Panel } from '$lib/ui';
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

  const serverScope = useServerScope();
  const formats = { chat: RoomFormat.CHAT, call: RoomFormat.CALL, forum: RoomFormat.FORUM };
  type FormatValue = keyof typeof formats;
  const isForum = $derived(room.format === RoomFormat.FORUM);
  const format = new DraftField<FormatValue>(() =>
    isForum ? 'forum' : room.format === RoomFormat.CALL ? 'call' : 'chat'
  );
  /** Answers the open Forum confirmation. Undefined while no dialog is open. */
  let answerConfirmation = $state.raw<(confirmed: boolean) => void>();
  let form = $state<SettingsForm>();
  const title = $derived(m(room.isConversation ? 'room.conversation.format' : 'room.format.label'));
  const options = $derived([
    { value: 'chat', label: m('room.format.chat') },
    { value: 'call', label: m('room.format.call') },
    ...(isForum || serverScope.store.serverInfo.supportsForumRooms
      ? [{ value: 'forum', label: m('room.format.forum') }]
      : [])
  ]);

  async function save(): Promise<boolean> {
    if (format.value === 'forum' && !isForum) {
      const confirmed = await new Promise<boolean>((resolve) => (answerConfirmation = resolve));
      answerConfirmation = undefined;
      if (!confirmed) return false;
    }
    return onSave({ format: formats[format.value] });
  }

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
    onSave={save}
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

<ConfirmDialog
  visible={answerConfirmation !== undefined}
  title={m('room.forum.convert_title')}
  actionLabel={m('room.forum.convert_action')}
  onconfirm={() => answerConfirmation?.(true)}
  onclose={() => answerConfirmation?.(false)}
>
  <p>{m('room.forum.convert_body')}</p>
</ConfirmDialog>
