<script lang="ts">
  import { errorMessage } from '$lib/utils/errorMessage';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { m } from '$lib/i18n/messages';
  import { createRoomCommandAPI } from '@chatto/client/api/rooms';
  import { RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';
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
    /**
     * The room group the new channel room is placed into. Without a group, the
     * dialog creates a conversation: a private room without a group (ADR-134).
     */
    groupId?: string;
    visible?: boolean;
    onclose?: () => void;
    onroomcreated?: (roomId: string) => void;
  } = $props();

  const serverScope = useServerScope();
  const conversation = $derived(!groupId);
  const supportsPrivateRooms = $derived(
    serverScope.store.serverInfo?.supportsPrivateRooms ?? false
  );

  const supportsRoomFormats = $derived(serverScope.store.serverInfo?.supportsRoomFormats ?? false);
  const formatOptions = $derived([
    { value: 'chat', label: m('room.format.chat') },
    { value: 'call', label: m('room.format.call') }
  ]);

  // A private room can have no name, so the name rules depend on the private flag.
  const schema = z
    .object({
      name: z.string(),
      private: z.boolean(),
      format: z.enum(['chat', 'call'])
    })
    .superRefine((values, ctx) => {
      const error = roomNameValidationError(values.name, {
        private: conversation || values.private
      });
      if (!error) return;
      ctx.addIssue({
        code: 'custom',
        path: ['name'],
        message:
          error === 'empty'
            ? m('room.create.name_required')
            : error === 'too_long'
              ? m('room.management.room_name_too_long')
              : m('room.management.room_name_invalid')
      });
    });

  const form = createFormState(schema, {
    name: '',
    private: false,
    format: 'chat'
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
      const api = serverScope.connection.getAPI(createRoomCommandAPI);
      const created = await api.createRoom({
        name: conversation ? '' : normalizeRoomName(values.name),
        description: null,
        groupId,
        universal: false,
        private: conversation || values.private,
        threadingMode: RoomThreadingMode.ENABLED,
        format: values.format === 'call' ? RoomFormat.CALL : undefined
      });
      const roomId = created?.id;
      if (!roomId) throw new Error(m('room.create.failed'));

      if (!conversation && !values.private) await api.joinRoom(roomId);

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
  title={conversation ? m('room.create.new_conversation') : m('room.management.create_room')}
  size="sm"
  submitLabel={conversation
    ? m('room.create.new_conversation')
    : m('room.create.submit_and_configure')}
  submitIcon="iconify icon-[uil--plus]"
  submitLoadingText={m('room.create.creating')}
  loading={isLoading}
  disabled={!form.isValid ||
    ((conversation || form.values.private) && !supportsPrivateRooms) ||
    (form.values.format === 'call' && !supportsRoomFormats)}
  error={submitError}
  onsubmit={handleSubmit}
  onclose={handleClose}
>
  {#if conversation}
    <p class="text-sm text-muted">{m('room.create.conversation_description')}</p>
  {:else}
    <TextInput
      id="room-name"
      label={m('room.create.name_label')}
      bind:value={form.values.name}
      error={form.fieldError('name')}
      oninput={handleNameInput}
      placeholder={m('room.create.name_placeholder')}
      disabled={isLoading}
    />
  {/if}
  {#if supportsRoomFormats || form.values.format === 'call'}
    <Select
      id="room-format"
      label={m('room.format.label')}
      options={formatOptions}
      value={form.values.format}
      onValueChange={(value) => {
        form.values.format = value === 'call' ? 'call' : 'chat';
      }}
      disabled={isLoading}
    />
  {/if}
  {#if !conversation && (supportsPrivateRooms || form.values.private)}
    <Checkbox
      id="room-private"
      bind:checked={form.values.private}
      label={m('room.create.private_label')}
      description={`${m('room.create.private_permanence')} ${m('room.create.private_description')}`}
      disabled={isLoading}
    />
  {/if}
</FormDialog>
