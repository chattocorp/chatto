import { m } from '$lib/i18n/messages';

/** The most visible code points that a thread title can have (FDR-070). */
export const TOPIC_TITLE_MAX_LENGTH = 200;

/** Trim a title and store it in NFC form, as the server does. */
export function normalizeTopicTitle(title: string): string {
  return title.trim().normalize('NFC');
}

/**
 * A localized error for a normalized title that the server would reject for
 * its length, or undefined. The server checks the remaining rules and returns
 * a validation error for them.
 */
export function topicTitleError(title: string): string | undefined {
  if (!title) return m('room.forum.title_required');
  if ([...title].length > TOPIC_TITLE_MAX_LENGTH) {
    return m('room.forum.title_too_long', { max: TOPIC_TITLE_MAX_LENGTH });
  }
  return undefined;
}
