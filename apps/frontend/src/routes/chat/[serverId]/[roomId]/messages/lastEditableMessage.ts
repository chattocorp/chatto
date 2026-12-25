import {
  isMessagePostedEvent,
  type TimelineEventView
} from '@chatto/client/timeline/timelineEvents';
import type { EditableMessage, RoomPermissions } from '$lib/state/room';
import { resolveMessageEventReferences } from './messageEventModel';

type FindLastEditableMessageOptions = {
  events: TimelineEventView[];
  currentUserId: string | null | undefined;
  roomPermissions: RoomPermissions;
  messageEditWindowSeconds: number;
  nowMs: number;
};

export function findLastEditableMessage({
  events,
  currentUserId,
  roomPermissions,
  messageEditWindowSeconds,
  nowMs
}: FindLastEditableMessageOptions): EditableMessage | null {
  if (!currentUserId) return null;

  const editWindowMs = messageEditWindowSeconds * 1000;

  for (let i = events.length - 1; i >= 0; i--) {
    const event = events[i];
    const message = event.event;
    if (event.actorId !== currentUserId) continue;
    if (!isMessagePostedEvent(message)) continue;
    if (message.body == null) continue;
    if (nowMs - new Date(event.createdAt).getTime() >= editWindowMs) continue;

    const refs = resolveMessageEventReferences(event.id, message);
    const threadRootEventId = refs.editThreadRootEventId;
    const channelEchoEventId = refs.editChannelEchoEventId;

    return {
      eventId: refs.editEventId,
      body: message.body,
      threadRootEventId,
      channelEchoEventId,
      canAddChannelEcho:
        !!threadRootEventId && roomPermissions.canEchoMessage && roomPermissions.canPostMessage,
      canRemoveChannelEcho: !!threadRootEventId && !!channelEchoEventId
    };
  }

  return null;
}
