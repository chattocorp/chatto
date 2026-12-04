<script lang="ts">
  import { errorMessage } from '$lib/utils/errorMessage';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { m } from '$lib/i18n/messages';
  import { createRoomCommandAPI } from '@chatto/client/api/rooms';
  import { RoomMode } from '@chatto/api-types/api/v1/rooms_pb';
  import { normalizeRoomName, roomNameValidationError } from '@chatto/client/util/roomName';
  import { Checkbox, Select, TextInput, createFormState, z } from '$lib/ui/form';
  import { FormDialog } from '$lib/ui';
  import { RoomThreadingMode } from '@chatto/client/util/roomThreading';

  let {
    groupId,
    visible = $bindable(true),
    onclose,
    onroomcreated
  }: {
    /** The room group the new channel room is placed into. */
    groupId?: string;
    visible?: boolean;
    onclose?: () => void;
    onroomcreated?: (roomId: string) => void;
  } = $props();

  const serverScope = useServerScope();
  const supportsPrivateRooms = $derived(
    serverScope.store.serverInfo?.supportsPrivateRooms ?? false
  );

  const supportsRoomModes = $derived(serverScope.store.serverInfo?.supportsRoomModes ?? false);
  const modeOptions = $derived([
    { value: 'chat', label: m('room.mode.chat') },
    { value: 'call', label: m('room.mode.call') }
  ]);

  const roomNameSchema = z
    .string()
    .refine((name) => roomNameValidationError(name) !== 'empty', m('room.create.name_required'))
    .refine(
      (name) => roomNameValidationError(name) !== 'too_long',
      m('room.management.room_name_too_long')
    )
    .refine(
      (name) => roomNameValidationError(name) !== 'invalid',
      m('room.management.room_name_invalid')
    );

  const schema = z.object({
    name: roomNameSchema,
    private: z.boolean(),
    mode: z.enum(['chat', 'call'])
  });

  const form = createFormState(schema, {
    name: '',
    private: false,
    mode: 'chat'
  });

  let isLoading = $state(false);
  /** Server-side / network error from the mutations. Validation errors live on form. */
  let submitError = $state('');

  function clearSubmitError() {
    submitError = '';
  }

  function handleNameInput() {
    form.touch('name');
    clearSubmitError();
  }

  function handleClose() {
    visible = false;
    onclose?.();
  }

  const handleSubmit = form.handleSubmit(async (values) => {
    isLoading = true;
    submitError = '';

    try {
      const targetGroupId = groupId;
      if (!targetGroupId) {
        submitError = m('room.create.missing_group');
        return;
      }

      const api = serverScope.connection.getAPI(createRoomCommandAPI);
      const created = await api.createRoom({
        name: normalizeRoomName(values.name),
        description: null,
        groupId: targetGroupId,
        universal: false,
        private: values.private,
        threadingMode: RoomThreadingMode.ENABLED,
        mode: values.mode === 'call' ? RoomMode.CALL : undefined
      });
      const roomId = created?.id;
      if (!roomId) throw new Error(m('room.create.failed'));

      if (!values.private) await api.joinRoom(roomId);

      if (!serverScope.isCurrent()) return;
      onroomcreated?.(roomId);
    } catch (err) {
      submitError = errorMessage(err, m('room.create.failed'));
    } finally {
      isLoading = false;
    }
  });
</script>

<FormDialog
  bind:visible
  title={m('room.management.create_room')}
  size="sm"
  submitLabel={m('room.create.submit_and_configure')}
  submitIcon="iconify icon-[uil--plus]"
  submitLoadingText={m('room.create.creating')}
  loading={isLoading}
  disabled={!form.isValid ||
    (form.values.private && !supportsPrivateRooms) ||
    (form.values.mode === 'call' && !supportsRoomModes)}
  error={submitError}
  onsubmit={handleSubmit}
  onclose={handleClose}
>
  <TextInput
    id="room-name"
    label={m('room.create.name_label')}
    bind:value={form.values.name}
    error={form.fieldError('name')}
    oninput={handleNameInput}
    placeholder={m('room.create.name_placeholder')}
    disabled={isLoading}
  />
  {#if supportsRoomModes || form.values.mode === 'call'}
    <Select
      id="room-mode"
      label={m('room.mode.label')}
      options={modeOptions}
      value={form.values.mode}
      onValueChange={(value) => {
        form.values.mode = value === 'call' ? 'call' : 'chat';
      }}
      disabled={isLoading}
    />
  {/if}
  {#if supportsPrivateRooms || form.values.private}
    <Checkbox
      id="room-private"
      bind:checked={form.values.private}
      label={m('room.create.private_label')}
      description={m('room.create.private_description')}
      disabled={isLoading}
    />
  {/if}
</FormDialog>
