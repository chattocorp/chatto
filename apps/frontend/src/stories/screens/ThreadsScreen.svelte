<!-- @component Story-only screen around the real threads page. -->
<script lang="ts">
  import { MessageSearchState, type MessageSearchAPI } from '@chatto/client/api/messageSearch';
  import type { createThreadAPI, FollowedThread } from '@chatto/client/api/threads';
  import type { TimelineEventView } from '@chatto/client/timeline/timelineEvents';
  import { MessageSearchStore } from '$lib/state/server/messageSearch';
  import { ReadViewRegistry } from '$lib/state/server/readViews';
  import ThreadsPage from '../../routes/chat/[serverId]/threads/+page.svelte';
  import { navigation, people } from './fixtures';
  import ServerScreen from './ServerScreen.svelte';

  type Person = keyof typeof people;

  function message(id: string, author: Person, createdAt: string, body: string): TimelineEventView {
    return {
      id,
      createdAt,
      actorId: author,
      actor: people[author],
      event: {
        kind: 'messagePosted',
        roomId: 'engineering',
        body,
        attachments: [],
        reactions: [],
        replyCount: 0,
        threadParticipants: []
      }
    };
  }

  function thread(
    roomId: string,
    [author, body]: [Person, string],
    repliers: Person[],
    lastReplyAt: string,
    hasUnreadReplies = false
  ): FollowedThread {
    const id = `${roomId}-${lastReplyAt}`;
    return {
      roomId,
      roomName: roomId,
      isDirectMessage: false,
      directMessageParticipants: [],
      threadRootEventId: id,
      title: null,
      rootMessage: message(id, author, lastReplyAt, body),
      latestReply: message(`${id}-reply`, repliers[0], lastReplyAt, 'Sounds good.'),
      replyCount: repliers.length,
      lastReplyAt,
      participants: repliers.map((replier) => people[replier]),
      participantCount: repliers.length,
      hasUnreadReplies
    };
  }

  const threads = [
    thread(
      'engineering',
      ['bob', 'Should the release candidate go out today or tomorrow?'],
      ['priya', 'haruka'],
      '2026-12-21T09:30:00Z',
      true
    ),
    thread(
      'design',
      ['haruka', 'New empty states for the thread list'],
      ['alice'],
      '2026-12-21T08:10:00Z'
    ),
    thread(
      'support',
      ['priya', 'A customer cannot open old attachments'],
      ['bob', 'alice', 'amara'],
      '2026-12-18T15:45:00Z',
      true
    ),
    thread(
      'general',
      ['ingrid', 'Who joins the winter lunch on Thursday?'],
      ['amara', 'bob'],
      '2026-12-18T10:20:00Z'
    )
  ];
  const api: Pick<ReturnType<typeof createThreadAPI>, 'listFollowedThreads'> = {
    listFollowedThreads: async () => ({ threads, totalCount: threads.length, hasMore: false })
  };
  const searchAPI: MessageSearchAPI = {
    getStatus: async () => ({ state: MessageSearchState.READY, retryAfterMs: null }),
    searchMessages: async () => ({ results: [], nextCursor: null })
  };
  const messageSearch = new MessageSearchStore(searchAPI);
  void messageSearch.availability.ensureStatus();
</script>

<ServerScreen
  name="threads"
  page="threads"
  scope={{
    api,
    ui: {
      navigation,
      messageSearch,
      readViews: new ReadViewRegistry(),
      attention: { occurrences: [] }
    }
  }}
>
  <ThreadsPage />
</ServerScreen>
