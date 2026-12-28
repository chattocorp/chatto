<!-- @component Create a chat, voice, or forum room in a fixed room group. -->
<script lang="ts">
  import { RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';
  import { normalizeRoomName, roomNameValidationError } from '@chatto/client/util/roomName';
  import IsolatedText from '$lib/i18n/IsolatedText.svelte';
  import RoomCreationForm from '$lib/components/chat/RoomCreationForm.svelte';
  import { RoomThreadingMode } from '@chatto/client/util/roomThreading';
  import { m } from '$lib/i18n/messages';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { ChoiceGroup, Hint, SegmentedControl } from '$lib/ui';
  import { shouldAutoFocus } from '$lib/utils/shouldAutoFocus';
  import { TextInput } from '$lib/ui/form';

  let {
    group,
    initialName = '',
    canCreate = true,
    visible = $bindable(true),
    onclose,
    onready,
    onopenroom,
    onopensettings
  }: {
    group: { id: string; name: string };
    initialName?: string;
    canCreate?: boolean;
    visible?: boolean;
    onclose?: () => void;
    onready?: () => void;
    onopenroom: (roomId: string) => void;
    onopensettings: (roomId: string) => void;
  } = $props();

  const scope = useServerScope();
  const info = $derived(scope.store.serverInfo);
  let format = $state<'chat' | 'call' | 'forum'>('chat');
  const formats = { chat: undefined, call: RoomFormat.CALL, forum: RoomFormat.FORUM } as const;
  let isPrivate = $state(false);
  let name = $derived(initialName);
  let touched = $state(false);
  let nameTaken = $state(false);
  const nameError = $derived.by(() => {
    if (!isPrivate && nameTaken) return m('room.create.name_taken');
    const issue = roomNameValidationError(name, { private: isPrivate });
    if (issue === 'empty') return m('room.create.name_required');
    if (issue === 'too_long') return m('room.management.room_name_too_long');
    if (issue) return m('room.management.room_name_invalid');
  });
  const valid = $derived(
    canCreate &&
      (format === 'chat' ||
        !!(format === 'forum' ? info?.supportsForumRooms : info?.supportsRoomFormats)) &&
      (!isPrivate || !!info?.supportsPrivateRooms) &&
      !nameError
  );
</script>

<RoomCreationForm
  bind:visible
  title={m('room.create.title_in_group', { group: group.name })}
  submitLabel={m('room.management.create_room')}
  submitIcon="iconify icon-[uil--plus]"
  room={{
    name: normalizeRoomName(name),
    groupId: group.id,
    private: isPrivate,
    // A Forum room always uses Required threading (FDR-070).
    ...(format === 'forum' && { threadingMode: RoomThreadingMode.REQUIRED }),
    format: formats[format]
  }}
  {valid}
  onnameconflict={() => (nameTaken = true)}
  {onclose}
  {onready}
  {onopenroom}
  {onopensettings}
>
  {#snippet titleContent()}
    <IsolatedText text={m('room.create.title_in_group', { group: '{name}' })} name={group.name} />
  {/snippet}
  {#snippet children(loading, clearError)}
    <div class="flex flex-col gap-3 sm:gap-5">
      {#if !canCreate}
        <Hint tone="warning">{m('room.create.permission_revoked')}</Hint>
      {/if}
      <TextInput
        id="room-name"
        autofocus={shouldAutoFocus()}
        label={isPrivate ? m('room.create.optional_name_label') : m('room.create.name_label')}
        prominent
        bind:value={name}
        error={touched || initialName ? nameError : undefined}
        oninput={() => {
          nameTaken = false;
          touched = true;
          clearError();
        }}
        placeholder={m('room.create.name_placeholder')}
        disabled={loading}
      />
      {#if info?.supportsPrivateRooms}
        <div class="flex flex-col gap-1">
          <span class="font-medium" aria-hidden="true">{m('room.create.access_label')}</span>
          <ChoiceGroup
            label={m('room.create.access_label')}
            options={[
              {
                value: 'public',
                label: m('room.create.public'),
                description: m('room.create.public_hint')
              },
              {
                value: 'private',
                label: m('room.create.private'),
                description: m('room.create.private_hint')
              }
            ]}
            value={isPrivate ? 'private' : 'public'}
            disabled={loading}
            dense
            onchange={(value) => {
              isPrivate = value === 'private';
              clearError();
            }}
          />
        </div>
      {/if}
      <div class="flex flex-col gap-1">
        <span aria-hidden="true" class="font-medium">{m('room.format.label')}</span>
        <div class="segmented-control-group max-md:w-full">
          <SegmentedControl
            label={m('room.format.label')}
            options={[
              { value: 'chat', label: m('room.create.chat') },
              { value: 'call', label: m('room.create.call'), disabled: !info?.supportsRoomFormats },
              ...(info?.supportsForumRooms || format === 'forum'
                ? ([{ value: 'forum', label: m('room.format.forum') }] as const)
                : [])
            ] as const}
            value={format}
            disabled={loading || !canCreate}
            onchange={(value) => {
              format = value;
              clearError();
            }}
          />
        </div>
        <Hint plain
          >{!info?.supportsRoomFormats
            ? m('room.create.call_unsupported')
            : format === 'call'
              ? m('room.create.call_hint')
              : format === 'forum'
                ? m('room.create.forum_hint')
                : m('room.create.chat_hint')}</Hint
        >
      </div>
    </div>
  {/snippet}
</RoomCreationForm>
