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

/** The most code points of a body preview that stands in for a missing title. */
const FALLBACK_TITLE_LENGTH = 80;

/**
 * A short stand-in for a topic without a title, such as an older thread or a
 * thread whose author's keys were erased: the first line of the opening post
 * without leading Markdown marks, or "Untitled topic" when the body is empty.
 */
export function topicFallbackTitle(body: string): string {
  const line =
    body
      .split('\n')
      .map((text) => text.replace(/^\s*(?:[#>*+-]+\s*|\d+[.)]\s+)*/, '').trim())
      .find((text) => text.length > 0) ?? '';
  if (!line) return m('room.forum.untitled_topic');
  const points = [...line.replace(/\s+/g, ' ')];
  return points.length > FALLBACK_TITLE_LENGTH
    ? `${points.slice(0, FALLBACK_TITLE_LENGTH - 1).join('')}…`
    : points.join('');
}
