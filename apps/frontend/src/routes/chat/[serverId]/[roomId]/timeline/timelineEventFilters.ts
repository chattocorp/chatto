import { TimelineEventKind, type TimelineEventView } from '@chatto/client/timeline/timelineEvents';

/** Removes activity that renders no row. Keep tombstones for the next filtering stage. */
export function filterTimelineActivity(
  events: readonly TimelineEventView[],
  showMembershipEvents: boolean
): TimelineEventView[] {
  return events.filter((event) => {
    switch (event.event?.kind) {
      case TimelineEventKind.RoomInvitationCreated:
        return (
          showMembershipEvents &&
          !!event.actor &&
          !event.actor.deleted &&
          !!event.event.recipient &&
          !event.event.recipient.deleted
        );
      case TimelineEventKind.UserJoinedRoom:
      case TimelineEventKind.UserLeftRoom:
        // SystemEventGroup omits membership activity without a visible actor.
        return showMembershipEvents && !!event.actor && !event.actor.deleted;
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
