/** Native alert text from current local data. Never creates stores or requests content. */
import {
  NotificationSignalKind,
  type NotificationOccurrenceItem
} from '@chatto/client/api/notifications';
import { messagePreviewText } from '$lib/render/messagePreviewText';
import type { ServerStateStore } from '@chatto/client/server/store';
import { formatAccountName } from '@chatto/client/timeline/accountName';
import { isMessagePostedEvent } from '@chatto/client/timeline/timelineEvents';
import { getReactionDisplay } from '$lib/emoji';
import { notificationActivitySummary } from '$lib/notifications/activitySummary';
import { listedRoom, roomNameById } from '$lib/render/roomName';
import { serverUi } from '$lib/state/servers/serverUi';

/** Format the activity immediately, adding message text only if it is already loaded. */
export function desktopNotificationContent(
  store: ServerStateStore,
  row: NotificationOccurrenceItem
): { title: string; body: string } {
  const navigation = serverUi(store).navigation;
  const listed = listedRoom(navigation, row.room?.id);
  // A direct message in a DM needs no room name. A conversation (ADR-134)
  // also sends direct messages, but it can have several members, so show it.
  const room =
    !row.room ||
    (row.signalKind === NotificationSignalKind.DIRECT_MESSAGE && !listed?.isConversation)
      ? ''
      : roomNameById(navigation, row.room.id, row.room.name);
  const roomIsPrivate = listed?.isPrivate;
  let preview = '';
  if (row.room && row.eventId && store.notifications.canDisplayOccurrence(row)) {
    const event = store.knownMessage(row.room.id, row.eventId);
    if (
      event &&
      isMessagePostedEvent(event.event) &&
      !event.event.deletedAt &&
      event.actorResolution !== 'deleted'
    ) {
      preview = messagePreviewText(
        event.event.body,
        event.event.attachments.length,
        event.event.hasUI
      );
    }
  }
  const actor =
    row.actor && !row.actor.deleted
      ? formatAccountName(row.actor.displayName || row.actor.login, row.actor)
      : undefined;
  return {
    title: notificationActivitySummary(row.signalKind, actor, {
      emoji: row.reactionEmoji ? getReactionDisplay(row.reactionEmoji) : ''
    }),
    body: [room && !roomIsPrivate ? `#${room}` : room, preview].filter(Boolean).join('\n')
  };
}
