/** Clipboard actions and user feedback for server and conversation links. */
import { buildRoomLinkURL, buildMessageLinkURL } from '$lib/chatLinks';
import { toast } from '$lib/ui/toast';
import { m } from '$lib/i18n/messages';
import { serverRegistry } from '$lib/client';
import { copyToClipboard } from '$lib/utils/copyToClipboard';

/** Build a link during the user gesture and report a failure even if it cannot be built. */
async function copyChatLink(buildUrl: () => string, success: string): Promise<void> {
  const failure = m('room.message.actions.copy_link_failed');
  let url: string;
  try {
    url = buildUrl();
  } catch {
    toast.error(failure);
    return;
  }

  await copyToClipboard(url, { success, failure });
}

/** Copy the server's public root URL, independent of the current frontend route. */
export function copyServerLinkToClipboard(serverId: string): Promise<void> {
  return copyChatLink(() => {
    const server = serverRegistry.getServer(serverId);
    if (!server) throw new Error('Unknown server');
    return new URL('/', server.url).href;
  }, m('room.message.actions.link_copied'));
}

/** Copy a room URL and report clipboard or URL-generation failures. */
export function copyRoomLinkToClipboard(serverId: string, roomId: string): Promise<void> {
  return copyChatLink(
    () => buildRoomLinkURL(serverId, roomId),
    m('room.message.actions.link_copied')
  );
}

/** Copy a message URL and report clipboard or URL-generation failures. */
export function copyMessageLinkToClipboard(
  serverId: string,
  roomId: string,
  messageId: string,
  threadRootEventId?: string | null
): Promise<void> {
  return copyChatLink(
    () => buildMessageLinkURL(serverId, roomId, messageId, threadRootEventId),
    m('room.message.actions.message_link_copied')
  );
}
