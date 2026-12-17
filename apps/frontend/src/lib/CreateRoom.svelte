<!-- @component Create a chat or voice room in a room group. -->
<script lang="ts">
  import { RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';
  import { normalizeRoomName, roomNameValidationError } from '@chatto/client/util/roomName';
  import RoomCreationForm from '$lib/components/chat/RoomCreationForm.svelte';
  import { m } from '$lib/i18n/messages';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { Select, TextInput } from '$lib/ui/form';

  let {
    groupId,
    groups,
    visible = $bindable(true),
    onclose,
    onroomcreated
  }: {
    /** Open with this group selected. Only groups that allow creation are offered. */
    groupId: string;
    groups: readonly { id: string; name: string }[];
    visible?: boolean;
    onclose?: () => void;
    onroomcreated?: (roomId: string) => void;
  } = $props();

  const scope = useServerScope();
  const info = $derived(scope.store.serverInfo);
  let destination = $derived(groupId);
  let template = $state<'chat' | 'call'>('chat');
  const canCreate = $derived(groups.some((group) => group.id === destination));
  const templates = $derived([
    {
      id: 'chat',
      icon: 'icon-[uil--comment-alt-lines]',
      title: m('room.create.chat'),
      hint: m('room.create.chat_hint'),
      available: canCreate
    },
    {
      id: 'call',
      icon: 'icon-[uil--phone]',
      title: m('room.create.call'),
      hint: info?.supportsRoomFormats
        ? m('room.create.call_hint')
        : m('room.create.call_unsupported'),
      available: canCreate && info?.supportsRoomFormats
    }
  ] as const);

  let access = $state('public');
  let name = $state('');
  let touched = $state(false);

  const isPrivate = $derived(access === 'private');
  const groupOptions = $derived(groups.map((group) => ({ value: group.id, label: group.name })));
  const accessOptions = $derived([
    { value: 'public', label: m('room.create.public') },
    { value: 'private', label: m('room.create.private') }
  ]);
  const nameError = $derived.by(() => {
    const issue = roomNameValidationError(name, { private: isPrivate });
    if (issue === 'empty') return m('room.create.name_required');
    if (issue === 'too_long') return m('room.management.room_name_too_long');
    if (issue) return m('room.management.room_name_invalid');
  });
  const valid = $derived(
    templates.some((t) => t.id === template && t.available) &&
      (!isPrivate || info?.supportsPrivateRooms) &&
      !nameError
  );
</script>

<RoomCreationForm
  bind:visible
  title={m('room.create.title')}
  submitLabel={m('room.management.create_room')}
  submitIcon="iconify icon-[uil--plus]"
  room={{
    name: normalizeRoomName(name),
    groupId: destination,
    private: isPrivate,
    format: template === 'call' ? RoomFormat.CALL : undefined
  }}
  {valid}
  {onclose}
  {onroomcreated}
>
  {#snippet children(loading, clearError)}
    <div class="flex flex-col gap-3 sm:gap-5">
      <TextInput
        id="room-name"
        label={isPrivate ? m('room.create.optional_name_label') : m('room.create.name_label')}
        prominent
        bind:value={name}
        error={touched ? nameError : undefined}
        oninput={() => {
          touched = true;
          clearError();
        }}
        placeholder={m('room.create.name_placeholder')}
        disabled={loading}
      />
      <fieldset class="grid min-w-0 grid-cols-1 gap-2 sm:grid-cols-2" disabled={loading}>
        <legend class="sr-only">{m('room.format.label')}</legend>
        {#each templates as option (option.id)}
          {@const active = option.available && template === option.id}
          <label
            class={[
              'relative flex min-w-0 items-center gap-2 tile p-2 text-start ring-inset has-focus-visible:outline-2 has-focus-visible:outline-offset-2 has-focus-visible:outline-action sm:flex-col sm:items-start sm:p-4',
              option.available
                ? 'cursor-pointer tile-interactive'
                : 'cursor-not-allowed opacity-50',
              active ? 'bg-action/5 ring-2 ring-action' : 'ring-1 ring-border'
            ]}
          >
            <input
              type="radio"
              class="sr-only"
              name="room-template"
              value={option.id}
              checked={active}
              disabled={!option.available}
              onchange={() => {
                template = option.id;
                clearError();
              }}
              aria-label={option.title}
              aria-describedby={`room-template-${option.id}-hint`}
            />
            <span
              class={[
                'iconify size-7 shrink-0',
                option.icon,
                active ? 'text-action' : 'text-muted'
              ]}
              aria-hidden="true"
            ></span>
            <span class="flex min-w-0 flex-1 flex-col gap-0.5 wrap-anywhere sm:gap-1">
              <span class={['pe-6 font-semibold sm:pe-0', active && 'text-action']}
                >{option.title}</span
              >
              <span id={`room-template-${option.id}-hint`} class="text-sm text-muted"
                >{option.hint}</span
              >
            </span>
            {#if active}
              <span
                class="iconify absolute end-2 top-2 icon-[uil--check-circle] size-5 text-action sm:end-3 sm:top-3"
                aria-hidden="true"
              ></span>
            {/if}
          </label>
        {/each}
      </fieldset>
      <div class={['grid min-w-0 gap-3', info?.supportsPrivateRooms && 'min-[370px]:grid-cols-2']}>
        <Select
          id="room-group"
          label={m('room.create.group')}
          leadingIcon="icon-[uil--layer-group]"
          options={groupOptions}
          bind:value={destination}
          disabled={loading || !groupOptions.length}
        />
        {#if info?.supportsPrivateRooms}
          <Select
            id="room-access"
            label={m('room.create.access')}
            description={isPrivate ? m('room.create.private_permanence') : undefined}
            leadingIcon={isPrivate ? 'icon-[uil--lock]' : 'icon-[uil--globe]'}
            options={accessOptions}
            bind:value={access}
            disabled={loading}
          />
        {/if}
      </div>
    </div>
  {/snippet}
</RoomCreationForm>
