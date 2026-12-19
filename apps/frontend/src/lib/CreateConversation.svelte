<!-- @component Start a private group conversation, optionally from an existing direct message. -->
<script lang="ts">
  import RoomCreationForm from '$lib/components/chat/RoomCreationForm.svelte';
  import RoomInvitees from '$lib/components/chat/RoomInvitees.svelte';
  import type { SelectedPerson } from '$lib/components/chat/submitRoomMembers';
  import { m } from '$lib/i18n/messages';
  import type { RoomMemberCandidate } from '$lib/query/roomMembers';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { Hint } from '$lib/ui';
  import { toast } from '$lib/ui/toast';

  let {
    dmPartner,
    visible = $bindable(true),
    onclose,
    onroomcreated
  }: {
    /** Add people from a DM includes the original partner in the new conversation. */
    dmPartner?: SelectedPerson;
    visible?: boolean;
    onclose?: () => void;
    onroomcreated?: (roomId: string) => void;
  } = $props();

  const scope = useServerScope();
  const info = $derived(scope.store.serverInfo);
  const title = $derived(m('room.create.conversation_title'));
  let selected = $state<RoomMemberCandidate[]>([]);
  const people = $derived([
    ...(dmPartner ? [dmPartner] : []),
    ...selected.filter(
      (user) => user.id !== dmPartner?.id && user.id !== scope.store.projectionViewerId
    )
  ]);
  const valid = $derived(
    !!info?.supportsPrivateRooms &&
      scope.store.permissions.canStartDMs &&
      (!dmPartner || people.length > 1) &&
      (!people.length || info.supportsPrivateRoomHistory)
  );
</script>

<RoomCreationForm
  bind:visible
  {title}
  submitLabel={m('room.create.start_conversation')}
  submitIcon="iconify icon-[uil--user-plus]"
  room={{ name: '', private: true }}
  {people}
  {valid}
  {onclose}
  onroomcreated={(id) => {
    toast.success(m('room.create.conversation_started'));
    onroomcreated?.(id);
  }}
>
  {#snippet titleContent()}
    <span class="flex items-center gap-2 text-lg sm:text-xl">
      <span class="iconify icon-[ph--users-three] size-6 shrink-0" aria-hidden="true"></span>
      <bdi>{title}</bdi>
    </span>
  {/snippet}
  {#snippet children(loading)}
    <RoomInvitees
      id="create-room-people"
      label={m('room.create.add_people')}
      bind:selected
      excludeId={dmPartner?.id}
      disabled={loading || !info?.supportsPrivateRoomHistory}
    />
    {#if dmPartner}
      <Hint>{m('room.create.dm_hint', { name: dmPartner.displayName || dmPartner.login })}</Hint>
    {/if}
  {/snippet}
</RoomCreationForm>
