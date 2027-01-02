<!-- @component Story-only screen around the real message search page, with results. -->
<script lang="ts">
  import {
    MessageSearchOrder,
    MessageSearchState,
    type MessageSearchAPI,
    type MessageSearchResult
  } from '@chatto/client/api/messageSearch';
  import { RoomKind } from '@chatto/client/api/roomDirectory';
  import { MessageSearchStore } from '$lib/state/servers/messageSearch';
  import SearchPage from '../../routes/chat/[serverId]/search/+page.svelte';
  import { navigation, people } from './fixtures';
  import ServerScreen from './ServerScreen.svelte';

  function result(
    id: string,
    author: keyof typeof people,
    roomName: string,
    createdAt: string,
    body: string
  ): MessageSearchResult {
    return {
      id,
      roomId: roomName,
      roomName,
      roomKind: RoomKind.CHANNEL,
      actorId: author,
      actor: { ...people[author], deleted: false, avatarUrl: null },
      body,
      createdAt,
      threadRootEventId: null,
      attachmentCount: 0,
      relevanceScore: 1
    };
  }

  const results = [
    result(
      'search-1',
      'bob',
      'engineering',
      '2026-12-21T09:12:00Z',
      'The **release** candidate is on staging. Please try the new thread view.'
    ),
    result(
      'search-2',
      'haruka',
      'design',
      '2026-12-18T14:40:00Z',
      'Screenshots for the release notes are ready for review.'
    ),
    result(
      'search-3',
      'priya',
      'support',
      '2026-12-16T11:05:00Z',
      'Two customers asked when the next release ships. Can I say Friday?'
    )
  ];
  const api: MessageSearchAPI = {
    getStatus: async () => ({ state: MessageSearchState.READY, retryAfterMs: null }),
    searchMessages: async () => ({ results, nextCursor: null })
  };
  const messageSearch = new MessageSearchStore(api);
  void messageSearch.availability.ensureStatus();
  void messageSearch.search({ query: 'release', order: MessageSearchOrder.RELEVANCE });
</script>

<ServerScreen name="search" page="search" scope={{ ui: { navigation, messageSearch } }}>
  <SearchPage />
</ServerScreen>
