<!-- @component Story-only screen around the real notifications page, with two servers. -->
<script lang="ts">
  import {
    NotificationAttentionLevel,
    NotificationSignalKind,
    type NotificationAPI,
    type NotificationOccurrenceItem
  } from '@chatto/client/api/notifications';
  import { NotificationStore } from '@chatto/client/server/notifications';
  import { provideAppUiState } from '$lib/state/appUi.svelte';
  import { createTestServerScope } from '$lib/test-utils/serverScope.svelte';
  import NotificationsPage from '../../routes/chat/notifications/NotificationsPage.svelte';
  import { navigation, people } from './fixtures';
  import ScreenFrame from './ScreenFrame.svelte';
  import ScreenRoomNav from './ScreenRoomNav.svelte';

  type SignalKind = NotificationOccurrenceItem['signalKind'];

  function notification(
    author: keyof typeof people,
    signalKind: SignalKind,
    roomId: string,
    createdAt: string,
    overrides: Partial<NotificationOccurrenceItem> = {}
  ): NotificationOccurrenceItem {
    const id = `${roomId}-${createdAt}`;
    return {
      id,
      createdAt,
      actor: { ...people[author], deleted: false, avatarUrl: null, customStatus: null },
      signalKind,
      targetSupported: true,
      room: { id: roomId, name: roomId },
      eventId: `event-${id}`,
      threadRootId: null,
      attentionLevel: NotificationAttentionLevel.AMBIENT,
      unread: false,
      ...overrides
    };
  }

  const important = { unread: true, attentionLevel: NotificationAttentionLevel.IMPORTANT };

  function server(serverId: string, name: string, occurrences: NotificationOccurrenceItem[]) {
    const api: Partial<NotificationAPI> = {
      batchDeleteNotificationOccurrences: async (ids) => ids.length
    };
    const notifications = new NotificationStore(api as NotificationAPI);
    notifications.occurrences = occurrences;
    notifications.consumedCount = notifications.totalCount = occurrences.length;
    notifications.hasLoaded = true;
    return createTestServerScope({
      serverId,
      viewer: people.alice,
      serverInfo: { name, iconUrl: null },
      store: { notifications },
      ui: { navigation }
    }).scope.store;
  }

  const stores = new Map([
    [
      'storybook',
      server('storybook', 'Local Development', [
        notification(
          'bob',
          NotificationSignalKind.DIRECT_MENTION,
          'engineering',
          '2026-12-21T09:30:00Z',
          important
        ),
        notification('priya', NotificationSignalKind.REPLY, 'support', '2026-12-21T08:45:00Z', {
          ...important,
          threadRootId: 'attachments'
        }),
        notification('haruka', NotificationSignalKind.REACTION, 'design', '2026-12-21T08:10:00Z', {
          reactionEmoji: 'heart'
        }),
        notification(
          'amara',
          NotificationSignalKind.ROOM_INVITATION,
          'incident-review',
          '2026-12-18T15:45:00Z',
          { eventId: '' }
        )
      ])
    ],
    [
      'open-source',
      server('open-source', 'Open Source', [
        notification(
          'ingrid',
          NotificationSignalKind.FOLLOWED_THREAD,
          'community-chat',
          '2026-12-21T07:55:00Z',
          { unread: true, threadRootId: 'winter-lunch' }
        ),
        notification('bob', NotificationSignalKind.ALL, 'announcements', '2026-12-18T10:20:00Z')
      ])
    ]
  ]);
  const registry = {
    servers: [
      {
        id: 'storybook',
        url: 'https://chat.example.test',
        name: 'Local Development',
        iconUrl: null
      },
      {
        id: 'open-source',
        url: 'https://community.example.test',
        name: 'Open Source',
        iconUrl: null
      }
    ],
    getStore: (id: string) => stores.get(id)!,
    tryGetStore: (id: string) => stores.get(id)
  };

  provideAppUiState();
</script>

<ScreenFrame>
  {#snippet sidebar()}<ScreenRoomNav current="notifications" />{/snippet}
  <NotificationsPage backHref="#server" {registry} />
</ScreenFrame>
