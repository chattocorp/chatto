import {
  isMessagePostedEvent,
  type TimelineEventView
} from '@chatto/client/timeline/timelineEvents';
import type { LatestThreadRootCandidate } from '$lib/components/composer/messageComposerState.svelte';

/** The composer suggests the latest thread for 30 minutes after its root was posted. */
const LATEST_THREAD_SUGGESTION_MS = 30 * 60 * 1000;

/**
 * Returns the latest room root when it has a thread, with the time at which the
 * composer stops suggesting it. The composer compares `expiresAt` with its
 * clock, so this function does not read the current time. Edits and new replies
 * do not extend the window. A newer flat or deleted root prevents an older
 * thread from qualifying. Events must be in timeline order, oldest first.
 */
export function latestThreadRootCandidate(
  events: readonly TimelineEventView[],
  roomId: string
): LatestThreadRootCandidate | null {
  if (!roomId) return null;

  for (let index = events.length - 1; index >= 0; index -= 1) {
    const event = events[index];
    if (!event || !isMessagePostedEvent(event.event)) continue;
    if (event.event.roomId !== roomId || event.event.threadRootEventId) continue;

    if (event.event.deletedAt || !event.event.threadExists) return null;
    const postedAt = Date.parse(event.createdAt);
    if (!Number.isFinite(postedAt)) return null;
    return { threadRootEventId: event.id, expiresAt: postedAt + LATEST_THREAD_SUGGESTION_MS };
  }

  return null;
}
