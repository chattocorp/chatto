import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
import { Timestamp } from '@bufbuild/protobuf';
import { Code, ConnectError } from '@connectrpc/connect';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { PresenceStatus as APIPresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
import { ViewerService } from '@chatto/api-types/api/v1/viewer_connect';
import { PrivilegedAssignmentSelection, TimeFormat } from '@chatto/api-types/api/v1/viewer_pb';
import { PasswordChangeAvailability, AccountDeletionAvailability } from '../actionAvailability.js';

import {
  createPrivilegedModeAPI,
  getCurrentUserViaConnect,
  getViewerStateViaConnect
} from '../viewer.js';
import type { ConnectAPIConfig } from '../connect.js';
import {
  fakeServer,
  mockService,
  receivedRequest,
  receivedContext
} from '../../testing/fakeServer.js';

const mocks = mockService(ViewerService);

function config(extra: Partial<ConnectAPIConfig> = {}) {
  return fakeServer((router) => router.service(ViewerService, mocks), extra);
}

describe('getCurrentUserViaConnect', () => {
  it.each([undefined, 0, 1, 99])(
    'preserves optional action enum value %s across transport and mapping',
    async (value) => {
      mocks.getViewer.mockReturnValue({
        user: {
          profile: { id: 'U1', login: 'alice' },
          actions: {
            changePassword: value as PasswordChangeAvailability | undefined,
            deleteAccount: value as AccountDeletionAvailability | undefined
          }
        }
      });
      const user = await getCurrentUserViaConnect(config());
      expect(user.actions?.changePassword).toBe(value);
      expect(user.actions?.deleteAccount).toBe(value);
    }
  );

  beforeEach(() => {
    vi.resetAllMocks();
  });

  it('loads current user state and maps protobuf fields', async () => {
    mocks.getViewer.mockReturnValue({
      user: {
        profile: {
          id: 'U1',
          login: 'alice',
          displayName: 'Alice',
          avatarUrl: 'https://cdn/avatar.webp',
          timezone: 'Europe/Berlin',
          customStatus: {
            emojiRef: { value: { case: 'unicode', value: '👋' } },
            text: 'here',
            expiresAt: Timestamp.fromDate(new Date('2026-06-01T12:00:00Z'))
          },
          presenceStatus: APIPresenceStatus.AWAY
        },
        deletionGraceDays: 7,
        hasVerifiedEmail: true,
        hasPassword: true,
        viewerCanDeleteAccount: true,
        lastLoginChange: Timestamp.fromDate(new Date('2026-05-20T09:30:00Z')),
        settings: {
          timezone: 'Europe/Berlin',
          timeFormat: TimeFormat.TIME_FORMAT_24_HOUR,
          shareTimezone: true
        }
      }
    });

    const user = await getCurrentUserViaConnect(config());

    expect(receivedContext(mocks.getViewer)?.timeoutMs()).toBeGreaterThan(9_000);
    expect(user).toEqual({
      deletionGraceDays: 7,
      supportsMessageReports: false,
      id: 'U1',
      login: 'alice',
      displayName: 'Alice',
      isBot: false,
      deleted: false,
      avatarUrl: 'https://cdn/avatar.webp',
      bio: null,
      publicTimezone: 'Europe/Berlin',
      customStatus: {
        emoji: '👋',
        text: 'here',
        expiresAt: '2026-06-01T12:00:00.000Z'
      },
      presenceStatus: PresenceStatus.AWAY,
      hasVerifiedEmail: true,
      hasPassword: true,
      viewerCanDeleteAccount: true,
      lastLoginChange: '2026-05-20T09:30:00.000Z',
      settings: {
        timezone: 'Europe/Berlin',
        timeFormat: TimeFormat.TIME_FORMAT_24_HOUR,
        shareTimezone: true
      }
    });
  });

  it('maps unspecified presence as offline', async () => {
    mocks.getViewer.mockReturnValue({
      user: {
        profile: {
          id: 'U2',
          login: 'bob',
          displayName: 'Bob',
          presenceStatus: APIPresenceStatus.UNSPECIFIED
        },
        hasVerifiedEmail: false,
        settings: { timeFormat: TimeFormat.TIME_FORMAT_UNSPECIFIED }
      }
    });

    const user = await getCurrentUserViaConnect(config());

    expect(user.presenceStatus).toBe(PresenceStatus.OFFLINE);
    expect(user.settings?.timeFormat).toBe(TimeFormat.TIME_FORMAT_AUTO);
    expect(user.publicTimezone).toBeNull();
    expect(user.customStatus).toBeNull();
    expect(user.hasPassword).toBe(false);
    expect(user.viewerCanDeleteAccount).toBe(false);
    expect(user.lastLoginChange).toBeNull();
  });

  it('loads viewer capabilities', async () => {
    mocks.getViewer.mockReturnValue({
      user: {
        profile: {
          id: 'U3',
          login: 'carol',
          displayName: 'Carol',
          presenceStatus: APIPresenceStatus.ONLINE
        },
        hasVerifiedEmail: true
      },
      privilegedMode: { available: true, roleSelection: { availableRoles: ['moderator'] } },
      capabilities: {
        grants: [
          { capability: 'admin.view', granted: true },
          { capability: 'dm.start', granted: true },
          { capability: 'admin.view-users', granted: true },
          { capability: 'user.manage-accounts', granted: true },
          { capability: 'role.assign', granted: true },
          { capability: 'role.view', granted: true },
          { capability: 'role.manage', granted: false },
          { capability: 'admin.view-system', granted: true },
          { capability: 'admin.view-audit', granted: true },
          { capability: 'user.manage-permissions', granted: true },
          { capability: 'user.manage-invites', granted: true }
        ]
      }
    });

    const viewer = await getViewerStateViaConnect(config());

    expect(viewer.privilegedMode.availableRoles).toEqual(['moderator']);
    expect(viewer).toEqual(
      expect.objectContaining({
        canViewAdmin: true,
        canStartDMs: true,
        canAdminViewUsers: true,
        canAdminManageAccounts: true,
        canAssignRoles: true,
        canAdminViewRoles: true,
        canAdminManageRoles: false,
        canAdminViewSystem: true,
        canAdminViewAudit: true,
        canManageUserPermissions: true,
        canManageInvites: true
      })
    );
  });

  it('leaves the reaction to a rejected viewer read to the caller', async () => {
    mocks.getViewer.mockImplementation(() => {
      throw new ConnectError('session expired', Code.Unauthenticated);
    });
    const onAuthenticationRequired = vi.fn();
    await expect(
      getViewerStateViaConnect(config({ serverId: 'origin', onAuthenticationRequired }))
    ).rejects.toMatchObject({
      code: Code.Unauthenticated
    });
    expect(onAuthenticationRequired).not.toHaveBeenCalled();
  });

  it('cancels a viewer read with the caller signal', async () => {
    await expect(
      getViewerStateViaConnect(config(), { signal: AbortSignal.abort() })
    ).rejects.toMatchObject({ code: Code.Canceled });
  });

  it('activates and deactivates privileged mode through the viewer service', async () => {
    const active = { available: true, active: true };
    const inactive = { available: true, active: false };
    const activeCapabilities = { grants: [{ capability: 'admin.view-system', granted: true }] };
    const inactiveCapabilities = {
      grants: [{ capability: 'admin.view-system', granted: false }]
    };
    const viewerPermissions = { permissions: [{ permission: 'invite.create', granted: true }] };
    const refreshedViewer = { privilegedMode: inactive, capabilities: inactiveCapabilities };
    mocks.activatePrivilegedRoles.mockReturnValue({
      privilegedMode: active,
      capabilities: activeCapabilities,
      viewerPermissions
    });
    mocks.deactivatePrivilegedMode.mockReturnValue({
      privilegedMode: inactive,
      capabilities: inactiveCapabilities,
      viewerPermissions
    });
    mocks.getViewer.mockReturnValue(refreshedViewer);
    const api = createPrivilegedModeAPI(config());

    await expect(api.activate(['moderator'])).resolves.toMatchObject({
      privilegedMode: active,
      capabilities: activeCapabilities,
      viewerPermissions
    });
    await expect(api.deactivate()).resolves.toMatchObject({
      privilegedMode: inactive,
      capabilities: inactiveCapabilities,
      viewerPermissions
    });
    await expect(api.refresh()).resolves.toMatchObject(refreshedViewer);
    expect(receivedRequest(mocks.activatePrivilegedRoles)?.roleNames).toEqual(['moderator']);
    expect(mocks.deactivatePrivilegedMode).toHaveBeenCalledOnce();
    expect(mocks.getViewer).toHaveBeenCalledOnce();
  });

  it('lists private local keys and submits the whole selection without fallback', async () => {
    const selection = new PrivilegedAssignmentSelection({
      serverRoleNames: ['moderator'],
      localAssignments: [
        {
          roleName: 'owner',
          target: { target: { case: 'thread', value: { roomId: 'R', threadRootEventId: 'E' } } }
        },
        { roleName: 'owner', target: { target: { case: 'roomId', value: 'R' } } }
      ]
    });
    const api = createPrivilegedModeAPI(config());
    mocks.listPrivilegedAssignments.mockReturnValue({
      assignments: selection.localAssignments,
      page: { hasMore: true }
    });
    await expect(api.listAssignments(2, 2)).resolves.toMatchObject({
      assignments: selection.localAssignments,
      hasMore: true
    });
    expect(receivedRequest(mocks.listPrivilegedAssignments)?.page).toMatchObject({
      offset: 2,
      limit: 2
    });
    mocks.activatePrivilegedAssignments.mockReturnValueOnce({
      privilegedMode: { active: true, activeSelection: selection },
      capabilities: {},
      viewerPermissions: {}
    });
    await expect(api.activate(selection)).resolves.toMatchObject({
      privilegedMode: { activeSelection: selection }
    });
    expect(receivedRequest(mocks.activatePrivilegedAssignments)?.selection).toEqual(selection);
    mocks.activatePrivilegedAssignments.mockImplementationOnce(() => {
      throw new ConnectError('unavailable', Code.Unimplemented);
    });
    await expect(api.activate(selection)).rejects.toMatchObject({ code: Code.Unimplemented });
    expect(mocks.activatePrivilegedMode).not.toHaveBeenCalled();
    expect(mocks.activatePrivilegedRoles).not.toHaveBeenCalled();
    // A future oneof variant decodes as unset. Keep the raw page length for pagination.
    mocks.listPrivilegedAssignments.mockReturnValueOnce({
      assignments: [{ roleName: 'owner' }, selection.localAssignments[1]],
      page: { hasMore: true }
    });
    const page = await api.listAssignments(0, 2);
    expect(page.assignments).toHaveLength(2);
    expect(page.assignments[1]).toEqual(selection.localAssignments[1]);
    expect(page.hasMore).toBe(true);
  });

  it('rejects explicit selections when an older replica lacks the selective RPC', async () => {
    mocks.activatePrivilegedRoles.mockImplementation(() => {
      throw new ConnectError('unknown method', Code.Unimplemented);
    });
    mocks.activatePrivilegedMode.mockReturnValue({
      privilegedMode: { active: true },
      capabilities: {},
      viewerPermissions: {}
    });
    const api = createPrivilegedModeAPI(config());
    await expect(api.activate(['moderator'])).rejects.toMatchObject({ code: Code.Unimplemented });
    expect(mocks.activatePrivilegedMode).not.toHaveBeenCalled();
    await expect(api.activate([])).rejects.toMatchObject({ code: Code.Unimplemented });
    expect(mocks.activatePrivilegedMode).not.toHaveBeenCalled();
  });

  it('preserves other errors for empty selections', async () => {
    mocks.activatePrivilegedRoles.mockImplementation(() => {
      throw new ConnectError('denied', Code.PermissionDenied);
    });
    await expect(createPrivilegedModeAPI(config()).activate([])).rejects.toMatchObject({
      code: Code.PermissionDenied
    });
    expect(mocks.activatePrivilegedMode).not.toHaveBeenCalled();
  });

  it('keeps legacy all-role activation when callers omit the argument', async () => {
    mocks.activatePrivilegedMode.mockReturnValue({
      privilegedMode: { active: true },
      capabilities: {},
      viewerPermissions: {}
    });
    await createPrivilegedModeAPI(config()).activate();
    expect(mocks.activatePrivilegedMode).toHaveBeenCalledOnce();
    expect(mocks.activatePrivilegedRoles).not.toHaveBeenCalled();
  });

  it('rejects privileged-mode answers without state or permissions', async () => {
    const api = createPrivilegedModeAPI(config());
    for (const [method, mock] of [
      ['activate', mocks.activatePrivilegedMode],
      ['deactivate', mocks.deactivatePrivilegedMode]
    ] as const) {
      mock.mockReturnValueOnce({});
      await expect(api[method]()).rejects.toThrow('did not include state');
      mock.mockReturnValueOnce({ privilegedMode: { available: true, active: true } });
      await expect(api[method]()).rejects.toThrow('did not include effective permissions');
    }
  });

  it('rejects viewer answers without a user or profile', async () => {
    mocks.getViewer.mockReturnValueOnce({});
    await expect(getViewerStateViaConnect(config())).rejects.toThrow('did not include a user');
    mocks.getViewer.mockReturnValueOnce({ user: {} });
    await expect(getViewerStateViaConnect(config())).rejects.toThrow(
      'did not include a user profile'
    );
  });
});
