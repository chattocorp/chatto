import {
  isMessagePostedEvent,
  TimelineEventKind,
  type TimelineEventView
} from '@chatto/client/timeline/timelineEvents';

/**
 * Removes thread replies from the room timeline. A thread pane keeps them.
 * Read the setting only for message rows, so Svelte tracks it only when needed.
 */
export function filterTimelineEvents(
  events: readonly TimelineEventView[],
  filterThreadReplies: () => boolean
): TimelineEventView[] {
  return events.filter(({ event }) => {
    if (!isMessagePostedEvent(event)) return true;
    return !(filterThreadReplies() && event.threadRootEventId != null);
  });
}

/**
 * Removes activity that renders no row. Keep tombstones for the next filtering stage.
 * Read the membership setting only for joins and leaves.
 */
export function filterTimelineActivity(
  events: readonly TimelineEventView[],
  showMembershipEvents: () => boolean
): TimelineEventView[] {
  return events.filter((event) => {
    switch (event.event?.kind) {
      case TimelineEventKind.UserJoinedRoom:
      case TimelineEventKind.UserLeftRoom:
        return showMembershipEvents() && !!event.actor && !event.actor.deleted;
      case TimelineEventKind.RoomCreated:
      case TimelineEventKind.RoomUpdated:
      case TimelineEventKind.RoomDeleted:
        // These events must not own date headers or break message groups.
        return false;
      default:
        return true;
    }
  });
}
