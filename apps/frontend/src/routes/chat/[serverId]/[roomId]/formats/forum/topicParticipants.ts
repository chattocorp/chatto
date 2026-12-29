import type { UserAvatarUserView } from '@chatto/client/timeline/users';

/**
 * The participants of a topic for an avatar stack: the root author first,
 * then the reply authors in the server's order. Deleted users and repeated
 * users are left out.
 */
export function topicParticipants(
  author: UserAvatarUserView | null,
  threadParticipants: readonly UserAvatarUserView[],
  limit: number
): UserAvatarUserView[] {
  const people: UserAvatarUserView[] = author && !author.deleted ? [author] : [];
  for (const user of threadParticipants) {
    if (!user.deleted && !people.some((person) => person.id === user.id)) people.push(user);
  }
  return people.slice(0, limit);
}
