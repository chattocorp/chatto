/** Shared delivery and per-person error messages for both invitation forms. */
import { createRoomInvitationAPI } from '@chatto/client/api/roomInvitations';
import { StaleResponseError } from '@chatto/client/api/connect';
import { ConnectError } from '@connectrpc/connect';
import { m } from '$lib/i18n/messages';
import type { ServerScope } from '$lib/state/server/scope.svelte';
import { errorMessage } from '$lib/utils/errorMessage';

export type Invitee = { id: string; displayName: string; login: string };

/** Send one request at a time. Only failed recipients belong in a retry. */
export async function sendRoomInvitations<T extends Invitee>(
  scope: ServerScope,
  roomId: string,
  recipients: readonly T[],
  current: () => boolean,
  includeHistory = false
) {
  const failed: { recipient: T; message: string }[] = [];
  const api = scope.connection.getAPI(createRoomInvitationAPI);
  for (const recipient of recipients) {
    if (!current()) break;
    try {
      if (includeHistory) await api.createInvitation(roomId, recipient.id, { includeHistory });
      else await api.createInvitation(roomId, recipient.id);
    } catch (cause) {
      if (!current()) break;
      if (cause instanceof StaleResponseError) throw cause;
      const fallback = m('common.action_unavailable');
      failed.push({
        recipient,
        message: m('room.invitation.failed', {
          name: recipient.displayName || recipient.login,
          error: cause instanceof ConnectError ? errorMessage(cause, fallback) : fallback
        })
      });
    }
  }
  return failed;
}
