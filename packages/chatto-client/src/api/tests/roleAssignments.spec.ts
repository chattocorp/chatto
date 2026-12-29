import { Code, ConnectError } from '@connectrpc/connect';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { AdminUserService } from '@chatto/api-types/admin/v1/members_connect';
import { AdminPermissionService } from '@chatto/api-types/admin/v1/permissions_connect';
import { PermissionDecisionLevel } from '@chatto/api-types/admin/v1/permissions_pb';
import {
  createRoleAssignmentAPI,
  supportsScopedRoleAssignments,
  type RoleAssignmentScope
} from '../roleAssignments.js';
import { fakeServer, mockService, receivedRequest } from '../../testing/fakeServer.js';

const users = mockService(AdminUserService);
const permissions = mockService(AdminPermissionService);
const api = createRoleAssignmentAPI(
  fakeServer((router) =>
    router.service(AdminUserService, users).service(AdminPermissionService, permissions)
  )
);
const group = { tier: 'group', groupId: 'g' } as const;
const room = { tier: 'room', roomId: 'r' } as const;
const thread = { tier: 'thread', roomId: 'r', threadRootEventId: 'root' } as const;
const page = { offset: 1, limit: 2 };

describe('local role assignments', () => {
  beforeEach(() => vi.resetAllMocks());

  it('requires explicit discovery and never retries a rejected local request at server scope', async () => {
    expect(supportsScopedRoleAssignments(undefined)).toBe(false);
    expect(supportsScopedRoleAssignments([{ id: 'rolesAndPermissions' }])).toBe(false);
    expect(supportsScopedRoleAssignments([{ id: 'scopedRoleAssignments' }])).toBe(true);
    const reject = () => {
      throw new ConnectError('older replica', Code.Unimplemented);
    };
    users.assignRole.mockImplementation(reject);
    users.revokeRole.mockImplementation(reject);
    users.getUserRoleAssignments.mockImplementation(reject);
    permissions.explainPermissions.mockImplementation(reject);
    await expect(api.assignRole('u', { roleName: 'owner', scope: thread })).rejects.toMatchObject({
      code: Code.Unimplemented
    });
    await expect(api.revokeRole('u', { roleName: 'owner', scope: thread })).rejects.toMatchObject({
      code: Code.Unimplemented
    });
    await expect(api.getUserRoleAssignments('u', room)).rejects.toMatchObject({
      code: Code.Unimplemented
    });
    await expect(api.explainPermissions('u', room)).rejects.toMatchObject({
      code: Code.Unimplemented
    });
    expect(users.assignRole).toHaveBeenCalledOnce();
    expect(users.revokeRole).toHaveBeenCalledOnce();
    expect(users.getUserRoleAssignments).toHaveBeenCalledOnce();
    expect(permissions.explainPermissions).toHaveBeenCalledOnce();
  });

  it.each([group, room, thread])(
    'preserves the complete $tier key across commands and reads',
    async (target: RoleAssignmentScope) => {
      users.assignRole.mockReturnValue({});
      users.revokeRole.mockReturnValue({});
      await api.assignRole('u', { roleName: 'owner', scope: target });
      await api.revokeRole('u', { roleName: 'owner', scope: target });
      const assignment = receivedRequest(users.assignRole)?.assignment;
      expect(receivedRequest(users.assignRole)?.roleName).toBe('');
      expect(receivedRequest(users.revokeRole)?.roleName).toBe('');
      expect(assignment?.roleName).toBe('owner');
      expect(receivedRequest(users.revokeRole)).toMatchObject({ userId: 'u', assignment });
      users.getUserRoleAssignments.mockImplementation(({ userId, scope: target }) => ({
        assignments: {
          userId,
          scope: target,
          roleNames: ['owner'],
          assignableRoleNames: ['helper'],
          revocableRoleNames: ['owner']
        }
      }));
      expect(await api.getUserRoleAssignments('u', target)).toEqual({
        userId: 'u',
        scope: target,
        roleNames: ['owner'],
        assignableRoleNames: ['helper'],
        revocableRoleNames: ['owner']
      });
      users.listRoleAssignments.mockReturnValue({
        assignments: [{ userId: 'u', assignment }],
        page: { totalCount: 4n, hasMore: true }
      });
      expect(
        await api.listRoleAssignments({ userId: 'u', roleName: 'owner', scope: target }, page)
      ).toEqual({
        assignments: [{ userId: 'u', roleName: 'owner', scope: target }],
        totalCount: 4,
        hasMore: true
      });
      expect(receivedRequest(users.listRoleAssignments)).toMatchObject({
        userId: 'u',
        roleName: 'owner',
        scope: assignment?.scope,
        page
      });
      expect(users.getMember).not.toHaveBeenCalled();
    }
  );

  it('keeps covering assignments separate from the permission decision level', async () => {
    permissions.explainPermissions.mockImplementation(({ assignmentScope }) => ({
      assignmentScope,
      explanations: [{ permission: 'message.post', decidedAt: PermissionDecisionLevel.SERVER }],
      assignments: [{ roleName: 'helper' }, { roleName: 'helper', scope: assignmentScope }]
    }));
    const result = await api.explainPermissions('u', room);
    expect(result.assignments).toEqual([
      { roleName: 'helper' },
      { roleName: 'helper', scope: room }
    ]);
    permissions.explainPermissions.mockReturnValueOnce({});
    await expect(api.explainPermissions('u', room)).rejects.toThrow('mismatched');
    expect(result.explanations[0]?.decidedAt).toBe(PermissionDecisionLevel.SERVER);
  });

  it('uses the 0.6 form for server roles and rejects a missing scoped echo', async () => {
    users.assignRole.mockReturnValue({});
    await api.assignRole('u', { roleName: 'helper' });
    expect(receivedRequest(users.assignRole)).toMatchObject({ roleName: 'helper' });
    expect(receivedRequest(users.assignRole)?.assignment).toBeUndefined();
    users.getUserRoleAssignments.mockReturnValue({ assignments: { userId: 'u' } });
    await expect(api.getUserRoleAssignments('u', room)).rejects.toThrow('mismatched');
  });
  it('rejects an explicitly undefined scope before sending a server grant', async () => {
    await expect(api.assignRole('u', { roleName: 'owner', scope: undefined })).rejects.toThrow(
      'scope'
    );
    expect(users.assignRole).not.toHaveBeenCalled();
  });

  it('rejects missing filters, targets and mismatched responses', async () => {
    await expect(api.listRoleAssignments({}, page)).rejects.toThrow('filter');
    await expect(
      api.assignRole('u', { roleName: 'owner', scope: { ...thread, threadRootEventId: '' } })
    ).rejects.toThrow('target');
    await expect(
      api.revokeRole('u', { roleName: 'owner', scope: { ...group, groupId: '' } })
    ).rejects.toThrow('target');
    await expect(api.getUserRoleAssignments('u', { ...room, roomId: '' })).rejects.toThrow(
      'target'
    );
    expect(users.assignRole).not.toHaveBeenCalled();
    expect(users.revokeRole).not.toHaveBeenCalled();
    users.getUserRoleAssignments.mockReturnValue({
      assignments: { userId: 'u', scope: { target: { case: 'roomId', value: 'other' } } }
    });
    await expect(api.getUserRoleAssignments('u', room)).rejects.toThrow('mismatched');
    users.listRoleAssignments
      .mockReturnValueOnce({ assignments: [{ userId: 'u' }] })
      .mockReturnValueOnce({
        assignments: [{ userId: 'u', assignment: { roleName: 'owner', scope: {} } }]
      });
    await expect(api.listRoleAssignments({ roleName: 'owner' }, page)).rejects.toThrow(
      'Incomplete'
    );
    await expect(api.listRoleAssignments({ userId: 'u' }, page)).rejects.toThrow('unsupported');
  });
});
