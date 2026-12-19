import {
  TimelineEventKind,
  timelineEventKind,
  type TimelineEventView
} from '@chatto/client/timeline/timelineEvents';
import type { EventWithMeta } from '../messages/messageGrouping';

export type SystemGroupKind = 'join' | 'leave';

/**
 * A discriminated union representing items in the virtual list.
 * Day separators, unread separators, and the start-of-conversation marker
 * are their own items so that virtua can manage them as discrete entries
 * with measured heights.
 */
export type VirtualItem =
  | { type: 'start-marker'; key: string }
  | { type: 'day-separator'; key: string; label: string }
  | { type: 'unread-separator'; key: string }
  | { type: 'event'; key: string; event: TimelineEventView; isFirstInGroup: boolean }
  | {
      type: 'system-group';
      key: string;
      kind: SystemGroupKind;
      events: TimelineEventView[];
    };

function getSystemGroupKind(event: TimelineEventView): SystemGroupKind | null {
  switch (timelineEventKind(event.event)) {
    case TimelineEventKind.UserJoinedRoom:
      if (
        event.event.kind === TimelineEventKind.UserJoinedRoom &&
        event.event.addedBy !== undefined
      ) {
        return null;
      }
      return 'join';
    case TimelineEventKind.UserLeftRoom:
      // An attributed removal needs its own row, even between two leaves.
      if (
        event.event.kind === TimelineEventKind.UserLeftRoom &&
        event.event.removedBy !== undefined
      ) {
        return null;
      }
      return 'leave';
    default:
      return null;
  }
}

/**
 * Transform grouped event metadata into a flat array for the virtualizer.
 * Inserts the start-of-conversation marker, day separators, and the unread
 * separator as their own items.
 *
 * Consecutive `UserJoinedRoomEvent` (or consecutive `UserLeftRoomEvent`)
 * are coalesced into a single `system-group` item. The grouping breaks
 * on: a different event kind, a day separator (timezone-aware via
 * `showDaySeparator`), or the unread separator.
 */
export function buildVirtualItems(
  eventsWithMeta: EventWithMeta[],
  firstUnreadEventId: string | null,
  hasReachedStart: boolean,
  showStartMarker = true
): VirtualItem[] {
  const items: VirtualItem[] = [];

  let openGroup: {
    kind: SystemGroupKind;
    events: TimelineEventView[];
  } | null = null;

  const flushGroup = () => {
    if (!openGroup) return;
    // Key by the newest event in the group. When pagination prepends older
    // events that merge into this group, the newest event stays the same —
    // virtua keeps the cached height measurement and uses its scroll-shift
    // mechanism instead of treating the merged group as a brand new item.
    const lastId = openGroup.events[openGroup.events.length - 1].id;
    items.push({
      type: 'system-group',
      key: `system-group-${lastId}`,
      kind: openGroup.kind,
      events: openGroup.events
    });
    openGroup = null;
  };

  if (showStartMarker && hasReachedStart && eventsWithMeta.length > 0) {
    items.push({ type: 'start-marker', key: 'start-marker' });
  }

  for (const item of eventsWithMeta) {
    const { event, isFirstInGroup, showDaySeparator, dayLabel } = item;
    const systemKind = getSystemGroupKind(event);

    const hasDaySeparator = showDaySeparator;
    const hasUnreadSeparator = firstUnreadEventId !== null && event.id === firstUnreadEventId;

    // Any separator or a mismatched / non-system event breaks an open group.
    if (openGroup && (systemKind !== openGroup.kind || hasDaySeparator || hasUnreadSeparator)) {
      flushGroup();
    }

    if (hasDaySeparator) {
      items.push({
        type: 'day-separator',
        key: `day-${event.id}`,
        label: dayLabel
      });
    }

    if (hasUnreadSeparator) {
      items.push({
        type: 'unread-separator',
        key: `unread-separator-${event.id}`
      });
    }

    if (systemKind) {
      if (!openGroup) {
        openGroup = { kind: systemKind, events: [] };
      }
      openGroup.events.push(event);
      continue;
    }

    items.push({
      type: 'event',
      key: event.id,
      event,
      isFirstInGroup
    });
  }

  flushGroup();

  return items;
}
