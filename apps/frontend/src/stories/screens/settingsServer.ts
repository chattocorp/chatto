import { Timestamp } from '@bufbuild/protobuf';
import { AdminEventLogService } from '@chatto/api-types/admin/v1/event_log_connect';
import { AdminInvitationCodeService } from '@chatto/api-types/admin/v1/invitations_connect';
import { InvitationCodeStatus } from '@chatto/api-types/admin/v1/invitations_pb';
import { AdminJobService } from '@chatto/api-types/admin/v1/jobs_connect';
import { JobRetryAvailability, JobStatus } from '@chatto/api-types/admin/v1/jobs_pb';
import { AdminOAuthClientService } from '@chatto/api-types/admin/v1/oauth_clients_connect';
import { OauthClientPolicy, OauthClientSource } from '@chatto/api-types/admin/v1/oauth_clients_pb';
import { AdminPermissionService } from '@chatto/api-types/admin/v1/permissions_connect';
import { AdminServerService } from '@chatto/api-types/admin/v1/server_connect';
import { BotService } from '@chatto/api-types/api/v1/bots_connect';
import { DirectoryMember } from '@chatto/api-types/api/v1/member_directory_pb';
import { NotificationPolicyService } from '@chatto/api-types/api/v1/notifications_connect';
import { NotificationDeliveryMode } from '@chatto/api-types/api/v1/notifications_pb';
import { RoomKind } from '@chatto/api-types/api/v1/rooms_pb';
import { RoomService } from '@chatto/api-types/api/v1/rooms_connect';
import { AccountCreationPolicy } from '@chatto/api-types/api/v1/server_pb';
import { ServerService } from '@chatto/api-types/api/v1/server_state_connect';
import { UserService } from '@chatto/api-types/api/v1/user_service_connect';
import { ViewerService } from '@chatto/api-types/api/v1/viewer_connect';
import { ServerDiscoveryService } from '@chatto/api-types/chatto/discovery/v1/server_connect';
import { UserStore } from '@chatto/client/server/users';
import type { FakeServerRoutes } from '@chatto/client/testing/fakeServerConfig';
import { people, roomGroups, rooms } from './fixtures';
import { AdminRoomLayoutService } from '@chatto/api-types/admin/v1/room_layout_connect';

/** Fake services for the settings and administration screens. Each page reads only its own part. */

const at = (value: string) => Timestamp.fromDate(new Date(value));
const members = Object.values(people).map((person) => ({
  user: { id: person.id, login: person.login, displayName: person.displayName },
  roles: ['everyone']
}));
/** Returns a user store that already knows every example person. */
export function createUserStore(): UserStore {
  const users = new UserStore();
  for (const entry of members) users.seed(new DirectoryMember(entry));
  return users;
}
const member = (id: string) => members.find(({ user }) => user.id === id);

const bots = [
  ['deploy_bot', 'Deploy Bot', 'bob'],
  ['support_bot', 'Support Triage', 'priya'],
  ['calendar', 'Team Calendar', 'alice']
].map(([login, displayName, ownerUserId]) => ({
  user: { id: login, login, displayName, bot: { ownerUserId } },
  ownerUserId,
  createdAt: at('2026-09-14T10:00:00Z')
}));

const profile = {
  name: 'Local Development',
  version: '0.6.0',
  description: 'The place where we build Chatto.',
  welcomeMessage: 'Welcome! Read the news in **#announcements**, and say hello in **#general**.'
};
const motd = 'The **0.6 release** ships on Friday. Please test the beta.';

const invitationCodes = [
  ['WINTER-4821', 'New colleagues in January', InvitationCodeStatus.ACTIVE, 'alice'],
  ['DESIGN-7730', 'Freelance designers', InvitationCodeStatus.USED, 'priya'],
  ['BETA-1093', '', InvitationCodeStatus.EXPIRED, 'bob']
].map(([code, note, status, createdBy], index) => ({
  id: `invitation-${index}`,
  code: String(code),
  note: String(note),
  status: status as InvitationCodeStatus,
  createdBy: String(createdBy),
  createdAt: at(`2026-12-${20 - index * 4}T10:00:00Z`),
  expiresAt: at(`2026-12-${27 - index * 4}T10:00:00Z`)
}));

const jobs = [
  { type: 'webhook', status: JobStatus.RUNNING, attempts: 1, maxAttempts: 8 },
  { type: 'media', status: JobStatus.QUEUED, attempts: 0, maxAttempts: 5 },
  {
    type: 'webhook',
    status: JobStatus.FAILED,
    attempts: 8,
    maxAttempts: 8,
    failure: 'The endpoint returned HTTP 503.',
    retry: JobRetryAvailability.ALLOWED
  },
  { type: 'link_preview_media', status: JobStatus.SUCCEEDED, attempts: 1, maxAttempts: 5 },
  { type: 'asset_cleanup', status: JobStatus.SUCCEEDED, attempts: 2 }
].map((job, index) => ({
  ...job,
  id: `job-${index}`,
  version: '1',
  createdAt: at(`2026-12-21T10:${50 - index * 7}:00Z`),
  updatedAt: at(`2026-12-21T10:${51 - index * 7}:00Z`)
}));

const events = [
  ['MessagePostedEvent', 'room', 'general', 'bob'],
  ['UserJoinedRoomEvent', 'room', 'design', 'haruka'],
  ['LoginSucceededEvent', 'user', 'priya', 'priya'],
  ['RoleAssignedEvent', 'user', 'bob', 'alice'],
  ['RoomCreatedEvent', 'room', 'community-chat', 'alice']
].map(([eventType, aggregateType, aggregateId, actorId], index) => ({
  sequence: String(41_900 - index * 3),
  subject: `evt.${aggregateType}.${aggregateId}`,
  aggregateType,
  aggregateId,
  eventType,
  eventId: `event-${index}`,
  actorId,
  createdAt: at(`2026-12-21T10:${50 - index * 9}:00Z`),
  payloadJson: '{}'
}));

const permissions = [
  'server.manage',
  'room.create',
  'room.join',
  'room.list',
  'room.manage',
  'message.read',
  'message.post',
  'message.post-in-thread',
  'message.react',
  'message.attach',
  'message.manage',
  'call.join',
  'call.start',
  'user.invite',
  'user.manage-accounts',
  'role.manage'
];
const memberPermissions = permissions.filter((name) =>
  /^(message\.(?!manage)|call|room\.(join|list))/.test(name)
);
const tierRoles = [
  { name: 'admin', position: 900, allow: permissions, deny: [] },
  { name: 'moderator', position: 500, allow: ['message.manage', 'room.manage'], deny: [] },
  { name: 'contractors', position: 100, allow: [], deny: ['room.list', 'call.start'] },
  { name: 'everyone', position: 0, allow: memberPermissions, deny: [] }
].map(({ name, position, allow, deny }) => ({
  role: {
    name,
    displayName: name[0].toUpperCase() + name.slice(1),
    isSystem: name !== 'contractors',
    position
  },
  override: { permissions: allow, permissionDenials: deny }
}));

const oauthClients = [
  ['Chatto Desktop', 'https://desktop.example.com', OauthClientPolicy.TRUSTED, 14],
  ['Release Dashboard', 'https://releases.example.com', OauthClientPolicy.DEFAULT, 5],
  ['Old Reader', 'https://reader.example.org', OauthClientPolicy.BLOCKED, 1]
].map(([clientName, clientOrigin, policy, authorizedUserCount]) => ({
  clientId: `${clientOrigin}/client.json`,
  clientName: String(clientName),
  clientOrigin: String(clientOrigin),
  source: OauthClientSource.CIMD,
  policy: policy as OauthClientPolicy,
  redirectOrigins: [String(clientOrigin)],
  authorizedUserCount: Number(authorizedUserCount),
  firstAuthorizationAt: at('2026-10-02T10:00:00Z'),
  lastAuthorizationAt: at('2026-12-20T10:00:00Z')
}));

const suspensions = [
  ['general', 'ingrid', 'Repeated advertising', '2026-12-28T10:00:00Z'],
  ['support', 'haruka', 'Shared private customer data', undefined]
].map(([roomId, userId, reason, expiresAt], index) => ({
  id: `suspension-${index}`,
  roomId,
  room: { id: roomId, name: roomId, kind: RoomKind.CHANNEL },
  userId,
  user: member(userId!),
  moderatorId: 'bob',
  moderator: member('bob'),
  reason,
  createdAt: at('2026-12-19T10:00:00Z'),
  expiresAt: expiresAt ? at(expiresAt) : undefined
}));

const { PUSH_NOTIFICATION, IN_APP_NOTIFICATION, UNREAD_BADGE, OFF } = NotificationDeliveryMode;
const notificationModes = {
  directMessages: PUSH_NOTIFICATION,
  roomMessages: UNREAD_BADGE,
  directMentions: PUSH_NOTIFICATION,
  replies: IN_APP_NOTIFICATION,
  roleMentions: IN_APP_NOTIFICATION,
  hereMentions: UNREAD_BADGE,
  allMentions: OFF,
  followedThreads: IN_APP_NOTIFICATION,
  followedRooms: OFF,
  directCalls: PUSH_NOTIFICATION,
  roomCalls: OFF,
  roomInvitations: PUSH_NOTIFICATION,
  reactions: IN_APP_NOTIFICATION
};

const page = (items: unknown[]) => ({ totalCount: BigInt(items.length), hasMore: false });

export const settingsRoutes: FakeServerRoutes = (router) => {
  router.service(AdminRoomLayoutService, {
    listRoomGroups: () => ({
      groups: roomGroups.map((group) => ({
        id: group.id,
        name: group.name,
        viewerCanCreateRoom: true,
        items: rooms
          .filter((room) => group.roomIds.includes(room.id))
          .map((room) => ({
            item: {
              case: 'room' as const,
              value: {
                id: room.id,
                name: room.name,
                description: room.description ?? '',
                archived: room.archived,
                isUniversal: room.isUniversal,
                format: room.format
              }
            }
          }))
      }))
    })
  });
  router.service(AdminEventLogService, {
    listEvents: () => ({ entries: events, totalCount: BigInt(events.length) }),
    listEventTypes: () => ({ eventTypes: events.map(({ eventType }) => eventType) })
  });
  router.service(AdminInvitationCodeService, {
    listInvitationCodes: () => ({ invitationCodes, page: page(invitationCodes) })
  });
  router.service(AdminJobService, {
    listJobs: ({ status }) => ({ jobs: jobs.filter((job) => !status || job.status === status) })
  });
  router.service(AdminOAuthClientService, {
    listOAuthClients: () => ({ oauthClients, page: page(oauthClients) })
  });
  router.service(AdminPermissionService, {
    getRolePermissionTierMatrix: () => ({
      matrix: { applicablePermissions: permissions, roles: tierRoles }
    })
  });
  router.service(AdminServerService, {
    getServerConfig: () => ({
      config: {
        serverName: profile.name,
        description: profile.description,
        welcomeMessage: profile.welcomeMessage,
        motd,
        registration: { admission: AccountCreationPolicy.INVITE_ONLY }
      },
      publicProfile: profile
    }),
    getServerSecurityConfig: () => ({ blockedUsernames: ['admin', 'root', 'support'] })
  });
  router.service(BotService, {
    listBots: ({ search }) => {
      const matches = bots.filter(({ user }) =>
        `${user.login} ${user.displayName}`.toLowerCase().includes(search.toLowerCase())
      );
      return { bots: matches, page: page(matches) };
    }
  });
  router.service(NotificationPolicyService, {
    batchGetNotificationPolicies: ({ scopes }) => ({
      policies: scopes.map((scope) => ({
        scope,
        policy: { overrides: {}, effective: notificationModes }
      }))
    })
  });
  router.service(RoomService, {
    listSuspensions: () => ({ suspensions, page: page(suspensions) })
  });
  router.service(ServerDiscoveryService, { getServer: () => ({ profile }) });
  router.service(ServerService, {
    getMotd: () => ({ motd }),
    getRuntimeConfig: () => ({ runtime: { maxUploadSize: BigInt(25 * 1024 ** 2) } })
  });
  router.service(UserService, {
    batchGetUsers: ({ userIds }) => ({
      users: members.filter(({ user }) => userIds.includes(user.id))
    })
  });
  router.service(ViewerService, {
    getViewer: () => ({
      user: { profile: member('alice')!.user },
      viewerPermissions: { permissions: [{ permission: 'server.manage', granted: true }] }
    })
  });
};
