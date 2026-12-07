import { createContext, type Snippet } from 'svelte';
import type { MentionRole } from '@chatto/client/room/mentionRoles';

/**
 * Flat forum posts for one thread timeline, as on the topic page of a Forum
 * room (FDR-070). Each message shows the avatar in a gutter, a header row
 * (name, role badge, and date and time), the body below in line with the
 * name, and an action row that is always visible. A divider separates posts.
 * Messages are not grouped.
 */
export type ForumPostPresentation = {
  /** The opening post. It shows `heading` above itself and `summary` below. */
  rootEventId: string;
  /** The large topic title, with its controls. */
  heading?: Snippet;
  /** The topic summary below the opening post. */
  summary?: Snippet;
};

const [getForumPosts, setForumPosts, hasForumPosts] = createContext<() => ForumPostPresentation>();

/** Show the messages below this component as forum posts. Call during component initialization. */
export function provideForumPosts(presentation: () => ForumPostPresentation): void {
  setForumPosts(presentation);
}

/**
 * The forum-post presentation of the surrounding timeline, as a getter that
 * returns null outside forum posts. Call during component initialization.
 */
export function useForumPosts(): () => ForumPostPresentation | null {
  return hasForumPosts() ? getForumPosts() : () => null;
}

/**
 * The role to show as a badge beside an author: the most senior assigned role
 * with a display name. A higher position is more senior. The implicit
 * `everyone` role is never shown.
 */
export function forumPostRole(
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
