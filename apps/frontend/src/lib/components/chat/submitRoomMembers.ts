/** Submit a people selection and keep each failed person available for retry. */
import { createRoomInvitationAPI } from '@chatto/client/api/roomInvitations';
import { createRoomCommandAPI } from '@chatto/client/api/rooms';
import type { RoomMemberCandidate } from '$lib/query/roomMembers';
import type { ServerScope } from '$lib/state/servers/scope.svelte';
import { StaleResponseError } from '@chatto/client/api/connect';
import { ConnectError } from '@connectrpc/connect';
import { m } from '$lib/i18n/messages';
import { errorMessage } from '$lib/utils/errorMessage';

export type SelectedPerson = { id: string; displayName: string; login: string };

/** Send one request at a time. Only failed recipients belong in a retry. */
export async function submitRoomMembers<T extends SelectedPerson>(
  recipients: readonly T[],
  current: () => boolean,
  failure: 'room.create.person_failed' | 'room.invitation.failed',
  submit: (userId: string) => Promise<unknown>,
  isActive?: (recipient: T) => boolean
) {
  const failed: { recipient: T; message: string }[] = [];

  for (const recipient of recipients) {
    if (!current()) break;
    let reason = m('common.action_unavailable');
    try {
      if (!isActive || isActive(recipient)) {
        await submit(recipient.id);
        continue;
      }
    } catch (cause) {
      if (!current()) break;
      if (cause instanceof StaleResponseError) throw cause;
      if (cause instanceof ConnectError) reason = errorMessage(cause, reason);
    }
    failed.push({
      recipient,
      message: m(failure, { name: recipient.displayName || recipient.login, error: reason })
    });
  }
  return failed;
}

export function isActiveCandidate(scope: ServerScope, user: RoomMemberCandidate) {
  return !(scope.store.projection.users.get(user.id)?.user?.deactivated ?? user.deactivated);
}

/** Check each account just before sending. Keep unavailable people in the retry selection. */
export async function sendRoomInvitations(
  scope: ServerScope,
  roomId: string,
  selected: readonly RoomMemberCandidate[],
  current: () => boolean,
  { direct = false, includeHistory = false } = {}
) {
  const failed = await submitRoomMembers(
    [...selected],
    current,
    direct ? 'room.create.person_failed' : 'room.invitation.failed',
    (userId) => {
      if (direct) {
        return scope.connection
          .getAPI(createRoomCommandAPI)
          .addMember({ roomId, userId, includeHistory });
      }
      const api = scope.connection.getAPI(createRoomInvitationAPI);
      return includeHistory
        ? api.createInvitation(roomId, userId, { includeHistory: true })
        : api.createInvitation(roomId, userId);
    },
    (user) => isActiveCandidate(scope, user)
  );
  return {
    selected: failed.map((item) => item.recipient),
    error: failed.map((item) => item.message).join(' ') || null
  };
}
