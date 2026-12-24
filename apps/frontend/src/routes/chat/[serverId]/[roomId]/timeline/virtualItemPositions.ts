import { isMessagePostedEvent } from '@chatto/client/timeline/timelineEvents';
import type { TimelineReadPosition } from './readThroughTracker';
import type { VirtualItem } from './virtualItems';

/** Searches back from the last visible row or, at the present bottom, the last loaded row. */
export function findReadPosition(
  items: readonly VirtualItem[],
  startIndex: number,
  latest: boolean
): TimelineReadPosition | null {
  for (let i = startIndex; i >= 0; i--) {
    const item = items[i];
    if (item.type !== 'event') continue;
    const payload = item.event.event;
    // The server ignores echoes as read anchors.
    if (!isMessagePostedEvent(payload) || payload.echoOfEventId != null) continue;
    return { eventId: item.event.id, createdAtMs: Date.parse(item.event.createdAt), latest };
  }
  return null;
}

/** Finds the timestamp for the Jump to Present button, skipping groups and separators. */
export function findFirstVisibleDate(items: readonly VirtualItem[], startIndex: number) {
  for (let i = startIndex; i < items.length; i++) {
    const item = items[i];
    if (item.type === 'event') return item.event.createdAt;
  }
  return null;
}

/**
 * Finds the first row that can anchor a restore. Skip date and unread separators
 * so they do not discard the reading position. A system group anchors on its first event.
 */
export function findViewportAnchor(items: readonly VirtualItem[], startIndex: number) {
  for (let i = startIndex; i < items.length; i++) {
    const item = items[i];
    if (item.type === 'event') return { index: i, event: item.event };
    if (item.type === 'system-group') {
      const event = item.events[0];
      return event ? { index: i, event } : null;
    }
  }
  return null;
}
