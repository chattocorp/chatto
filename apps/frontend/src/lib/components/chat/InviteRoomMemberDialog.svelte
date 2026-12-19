<!-- @component Add people to a conversation or invite them to a room. -->
<script lang="ts">
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { createSessionGuard } from '$lib/state/server/sessionGuard.svelte';
  import { StaleResponseError } from '@chatto/client/api/connect';
  import type { RoomListItem } from '@chatto/client/server/rooms';
  import { FormDialog } from '$lib/ui';
  import { m } from '$lib/i18n/messages';
  import { toast } from '$lib/ui/toast';
  import PrivateRoomHistoryField from './PrivateRoomHistoryField.svelte';

  import type { RoomMemberCandidate } from '$lib/query/roomMembers';
  import RoomInvitees from './RoomInvitees.svelte';
  import { submitRoomMembers } from './submitRoomMembers';
  import { createRoomCommandAPI } from '@chatto/client/api/rooms';
  import { createRoomInvitationAPI } from '@chatto/client/api/roomInvitations';

  let {
    room,
    onclose
  }: {
    room: Pick<
      RoomListItem,
      'id' | 'name' | 'isPrivate' | 'isConversation' | 'viewerCanShareHistory'
    >;
    onclose: () => void;
  } = $props();
  const scope = useServerScope();
  const session = createSessionGuard(scope);
  const supportsHistory = $derived(scope.store.serverInfo?.supportsPrivateRoomHistory ?? false);
  const canSend = $derived(!room.isPrivate || supportsHistory);
  let includeHistory = $state(false);
  let selected = $state<RoomMemberCandidate[]>([]);
  let sending = $state(false);
  let error = $state<string | null>(null);
  const activeSelected = $derived(selected.filter(isActive));

  function isActive(user: RoomMemberCandidate): boolean {
    return !(scope.store.projection.users.get(user.id)?.user?.deactivated ?? user.deactivated);
  }

  /** Invalidate pending sends before the parent clears the dialog's room target. */
  function close(): void {
    session.invalidate();
    onclose();
  }

  async function send(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    if (!activeSelected.length || sending || !canSend) return;
    const snapshot = session.snapshot();
    const targetRoom = room.id;
    const recipients = [...activeSelected];
    const shareHistory = room.isPrivate && room.viewerCanShareHistory && includeHistory;
    const direct = room.isConversation;
    const current = () =>
      session.isCurrent(snapshot) && targetRoom === room.id && direct === room.isConversation;
    sending = true;
    error = null;
    try {
      const failed = await submitRoomMembers(
        recipients,
        current,
        direct ? 'room.create.person_failed' : 'room.invitation.failed',
        (userId) => {
          if (direct) {
            return scope.connection.getAPI(createRoomCommandAPI).addMember({
              roomId: targetRoom,
              userId,
              includeHistory: shareHistory
            });
          }
          const api = scope.connection.getAPI(createRoomInvitationAPI);
          return shareHistory
            ? api.createInvitation(targetRoom, userId, { includeHistory: true })
            : api.createInvitation(targetRoom, userId);
        }
      );
      if (!current()) return;
      selected = failed.map((item) => item.recipient);
      error = failed.map((item) => item.message).join(' ') || null;
    } catch (cause) {
      if (!(cause instanceof StaleResponseError)) throw cause;
      if (current()) close();
      return;
    } finally {
      sending = false;
    }
    if (!selected.length) {
      if (!direct) toast.success(m('room.invitation.sent'));
      close();
    }
  }
</script>

<FormDialog
  visible
  title={room.isConversation
    ? m('room.create.add_people')
    : m('room.invitation.title', { room: room.name })}
  submitLabel={room.isConversation ? m('room.create.add_people') : m('room.invitation.send')}
  submitIcon="iconify icon-[uil--user-plus]"
  loading={sending}
  disabled={!activeSelected.length || !canSend}
  {error}
  onsubmit={send}
  oncloserequest={() => session.invalidate()}
  onclose={close}
>
  {#snippet description()}
    {room.isConversation ? m('room.create.add_description') : m('room.invitation.description')}
  {/snippet}
  <RoomInvitees
    isConversation={room.isConversation}
    id="room-invitation-recipient"
    roomId={room.id}
    label={m('room.invitation.members')}
    bind:selected
    disabled={sending}
  />
  {#if room.isPrivate}
    <PrivateRoomHistoryField
      id="room-invitation-history"
      invitation={!room.isConversation}
      bind:includeHistory
      supported={supportsHistory}
      canShareHistory={room.viewerCanShareHistory ?? false}
      disabled={sending}
    />
  {/if}
</FormDialog>
