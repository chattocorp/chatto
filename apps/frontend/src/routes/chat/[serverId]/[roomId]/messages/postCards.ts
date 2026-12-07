import { createContext, type Snippet } from 'svelte';
import type { MentionRole } from '@chatto/client/room/mentionRoles';

/**
 * Classic forum post cards for one thread timeline, as on the topic page of a
 * Forum room (FDR-070). Each message shows as a filled card with a header row
 * (avatar, name, role badge, and time) and the body below at full card width.
 * Messages are not grouped.
 */
export type PostCardPresentation = {
  /** The opening post. Its card shows `heading` above the header row. */
  rootEventId: string;
  /** The large topic title, with its controls. */
  heading?: Snippet;
};

const [getPostCards, setPostCards, hasPostCards] = createContext<() => PostCardPresentation>();

/** Show the messages below this component as post cards. Call during component initialization. */
export function providePostCards(presentation: () => PostCardPresentation): void {
  setPostCards(presentation);
}

/**
 * The post-card presentation of the surrounding timeline, as a getter that
 * returns null outside post cards. Call during component initialization.
 */
export function usePostCards(): () => PostCardPresentation | null {
  return hasPostCards() ? getPostCards() : () => null;
}

/**
 * The role to show as a badge beside an author: the most senior assigned role
 * with a display name. A higher position is more senior. The implicit
 * `everyone` role is never shown.
 */
export function postCardRole(
  assignedRoleNames: readonly string[] | undefined,
  catalog: readonly MentionRole[]
): string | null {
  if (!assignedRoleNames?.length) return null;
  let best: MentionRole | null = null;
  for (const role of catalog) {
    if (role.name === 'everyone' || !assignedRoleNames.includes(role.name)) continue;
    if (!best || role.position > best.position) best = role;
  }
  return best ? best.displayName || best.name : null;
}
