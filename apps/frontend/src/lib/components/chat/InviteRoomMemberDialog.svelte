<!-- @component Selects server members and sends independent room invitations. -->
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
  import { sendRoomInvitations } from './sendRoomInvitations';

  let {
    room,
    onclose
  }: {
    room: Pick<RoomListItem, 'id' | 'name' | 'isPrivate' | 'viewerCanShareHistory'>;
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
    const current = () => session.isCurrent(snapshot) && targetRoom === room.id;
    sending = true;
    error = null;
    try {
      const failed = await sendRoomInvitations(
        scope,
        targetRoom,
        recipients,
        current,
        shareHistory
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
      toast.success(m('room.invitation.sent'));
      close();
    }
  }
</script>

<FormDialog
  visible
  title={m('room.invitation.title', { room: room.name })}
  submitLabel={m('room.invitation.send')}
  submitIcon="iconify icon-[uil--user-plus]"
  loading={sending}
  disabled={!activeSelected.length || !canSend}
  {error}
  onsubmit={send}
  oncloserequest={() => session.invalidate()}
  onclose={close}
>
  {#snippet description()}
    {m('room.invitation.description')}
  {/snippet}
  <RoomInvitees
    id="room-invitation-recipient"
    roomId={room.id}
    label={m('room.invitation.members')}
    bind:selected
    disabled={sending}
  />
  {#if room.isPrivate}
    <PrivateRoomHistoryField
      id="room-invitation-history"
      invitation
      bind:includeHistory
      supported={supportsHistory}
      canShareHistory={room.viewerCanShareHistory ?? false}
      disabled={sending}
    />
  {/if}
</FormDialog>
