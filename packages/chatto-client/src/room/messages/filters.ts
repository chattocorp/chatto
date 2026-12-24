import {
  isMessagePostedEvent,
  timelineEventKind,
  type TimelineEventView
} from '../../timeline/timelineEvents.js';

export function isRootRoomEvent(event: TimelineEventView): boolean {
  const eventData = event.event;
  if (!eventData) return false;
  if (isMessagePostedEvent(eventData)) {
    // Echoes are root-level; thread replies (threadRootEventId set) are not.
    return !!eventData.echoOfEventId || !eventData.threadRootEventId;
  }
  return timelineEventKind(eventData) !== null;
}

export function isThreadEvent(
  event: TimelineEventView,
  roomId: string,
  threadRootEventId: string
): boolean {
  const eventData = event.event;
  if (!eventData || !('roomId' in eventData) || eventData.roomId !== roomId) return false;
  // Thread view only shows messages, not system events.
  if (!isMessagePostedEvent(eventData)) return false;
  if (event.id === threadRootEventId) return true;
  return eventData.threadRootEventId === threadRootEventId;
}
