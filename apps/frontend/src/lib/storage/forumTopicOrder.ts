import { globalSlot, type Codec } from '@chatto/client/storage/slot';

/** Sort order of the topic list of a Forum room: latest activity or newest topic. */
export type ForumTopicOrder = 'activity' | 'created';

const codec: Codec<ForumTopicOrder> = {
  serialize: (value) => value,
  parse: (raw) => (raw === 'activity' || raw === 'created' ? raw : undefined)
};

/**
 * The device-local sort order of Forum topic lists. One choice applies to
 * all Forum rooms on all servers. The default is latest activity.
 */
export const forumTopicOrderSlot = globalSlot<ForumTopicOrder>(
  'forumTopicOrder',
  'activity',
  codec
);
