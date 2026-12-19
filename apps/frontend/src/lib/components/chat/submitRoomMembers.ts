/** Submit a people selection and keep each failed person available for retry. */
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
  submit: (userId: string) => Promise<unknown>
) {
  const failed: { recipient: T; message: string }[] = [];

  for (const recipient of recipients) {
    if (!current()) break;
    try {
      await submit(recipient.id);
    } catch (cause) {
      if (!current()) break;
      if (cause instanceof StaleResponseError) throw cause;
      const fallback = m('common.action_unavailable');
      failed.push({
        recipient,
        message: m(failure, {
          name: recipient.displayName || recipient.login,
          error: cause instanceof ConnectError ? errorMessage(cause, fallback) : fallback
        })
      });
    }
  }
  return failed;
}
