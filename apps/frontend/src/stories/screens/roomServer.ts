import { Timestamp, type PartialMessage } from '@bufbuild/protobuf';
import { ListMembersResponse } from '@chatto/api-types/api/v1/member_directory_pb';
import type { MessageReaction } from '@chatto/api-types/api/v1/message_types_pb';
import { ListRoomsResponse } from '@chatto/api-types/api/v1/room_directory_pb';
import { RoomTimelinePage } from '@chatto/api-types/api/v1/room_timeline_pb';
import { RoomService } from '@chatto/api-types/api/v1/rooms_connect';
import { RoomKind } from '@chatto/api-types/api/v1/rooms_pb';
import { UserService } from '@chatto/api-types/api/v1/user_service_connect';
import { GetViewerResponse } from '@chatto/api-types/api/v1/viewer_pb';
import type { ConnectAPIConfig } from '@chatto/client/api/connect';
import { RealtimeResourceUpdate } from '@chatto/client/api/realtimeResources';
import { RealtimeProjectionUpdate } from '@chatto/client/realtime/eventBus';
import { EventBusManager } from '@chatto/client/server/realtimeTransport';
import { ServerConnection } from '@chatto/client/server/serverConnection';
import { ServerStateStore } from '@chatto/client/server/store';
import { fakeServer, type FakeServerRoutes } from '@chatto/client/testing/fakeServerConfig';
import { people, rooms } from './fixtures';

const roomId = 'general';
const users = Object.values(people).map(({ id, login, displayName, presenceStatus }) => ({
  id,
  login,
  displayName,
  presenceStatus
}));

type StoryMessage = {
  author: keyof typeof people;
  sentAt: string;
  body: string;
  reactions?: PartialMessage<MessageReaction>[];
};

const messages: StoryMessage[] = [
  {
    author: 'bob',
    sentAt: '2026-12-21T09:12:00Z',
    body: 'Morning everyone! The release branch is cut. Please hold back risky merges until **Thursday**.',
    reactions: [{ emoji: 'thumbsup', count: 3, hasReacted: true, previewUserIds: ['alice'] }]
  },
  {
    author: 'amara',
    sentAt: '2026-12-21T09:15:00Z',
    body: 'Can somebody look at the flaky upload test? It fails about one in twenty runs.'
  },
  {
    author: 'amara',
    sentAt: '2026-12-21T09:16:00Z',
    body: 'I have the logs, if that helps.'
  },
  {
    author: 'haruka',
    sentAt: '2026-12-21T09:31:00Z',
    body: 'Found it. The fixture raced the `processing` event:\n\n```ts\nawait upload.finished;\nexpect(preview).toBeVisible();\n```\n\nThe fix is up for review.'
  },
  {
    author: 'alice',
    sentAt: '2026-12-21T09:40:00Z',
    body: '> The fix is up for review.\n\nNice, that was quick! Next steps:\n\n- update the changelog\n- run the upgrade test\n- tag the release'
  }
];

const timeline = new RoomTimelinePage({
  events: messages.map(({ author, sentAt, body, reactions }, index) => {
    const id = `message-${index}`;
    const createdAt = Timestamp.fromDate(new Date(sentAt));
    return {
      id,
      createdAt,
      actorId: author,
      event: {
        case: 'messagePosted' as const,
        value: { message: { id, roomId, createdAt, actorId: author, body, reactions } }
      }
    };
  }),
  includes: { users: Object.fromEntries(users.map((user) => [user.id, user])) }
});

const membersById = (userIds: string[]) =>
  users.filter(({ id }) => userIds.includes(id)).map((user) => ({ user }));

const routes: FakeServerRoutes = (router) => {
  router.service(UserService, {
    batchGetUsers: ({ userIds }) => ({ users: membersById(userIds) })
  });
  router.service(RoomService, {
    getRoomEvents: () => ({ page: timeline }),
    // The member list loads each presence status on its own, then all members.
    listMembers: ({ presenceStatuses }) => {
      const found = users.filter(
        ({ presenceStatus }) =>
          presenceStatuses.length === 0 || presenceStatuses.includes(presenceStatus)
      );
      return new ListMembersResponse({
        userIds: found.map(({ id }) => id),
        page: { totalCount: BigInt(found.length) }
      });
    },
    batchGetMembers: ({ userIds }) => ({ members: membersById(userIds) }),
    markRoomAsRead: () => ({}),
    listPinnedMessages: () => ({}),
    getNotice: () => ({})
  });
};

/** A real connection whose requests go to the fake server. */
class StoryConnection extends ServerConnection {
  override get apiConfig(): ConnectAPIConfig {
    return fakeServer(routes, super.apiConfig);
  }
}

/**
 * Create a real server store that contains the `general` room and never opens a
 * realtime transport. The room screen needs the real store, because a room uses
 * its timeline, members, permissions, and sync state together. Call `dispose`
 * when the screen unmounts.
 */
export function createRoomServer() {
  const serverId = 'storybook-room';
  const connection = new StoryConnection({
    serverUrl: 'https://storybook.example.test',
    token: 'story-token',
    serverId
  });
  connection.status = 'connected';
  const store = new ServerStateStore(
    {
      id: serverId,
      url: 'https://storybook.example.test',
      name: 'Local Development',
      iconUrl: null,
      addedAt: 0
    },
    () => ({
      token: 'story-token',
      userId: people.alice.id,
      userLogin: people.alice.login,
      userDisplayName: people.alice.displayName,
      userAvatarUrl: null,
      reauthRequiredAt: null
    }),
    false,
    connection,
    { realtime: new EventBusManager({ liveServers: 'selected' }) }
  );

  const permissions = [
    'message.read',
    'message.post',
    'message.post-in-thread',
    'message.attach',
    'message.react'
  ].map((permission) => ({ permission, granted: true }));
  const resources = [
    { case: 'viewer', value: new GetViewerResponse({ user: { profile: users[0] } }) },
    {
      case: 'rooms',
      value: new ListRoomsResponse({
        rooms: rooms.map(({ id, name, description }) => ({
          room: {
            id,
            name,
            description: description ?? '',
            kind: RoomKind.CHANNEL,
            groupId: 'lobby'
          },
          viewerState: { isMember: true, permissions }
        }))
      })
    }
  ] as const;
  for (const resource of resources) {
    store.projection.apply(
      new RealtimeProjectionUpdate({ resource: new RealtimeResourceUpdate({ resource }) })
    );
  }
  store.currentUser.accept({
    ...people.alice,
    avatarUrl: null,
    settings: null,
    hasVerifiedEmail: true,
    hasPassword: true,
    viewerCanDeleteAccount: true
  });
  store.currentUser.loading = false;
  store.presence.applyComplete(
    users.map(({ id, presenceStatus }) => [id, presenceStatus] as const),
    store.presence.version
  );
  store.realtimeSync.markCaughtUp(undefined);

  return {
    roomId,
    scope: { serverId, connection, store },
    dispose() {
      store.dispose();
      connection.dispose();
    }
  };
}
