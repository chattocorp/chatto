import { Code, ConnectError } from '@connectrpc/connect';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { AdminUserService } from '@chatto/api-types/admin/v1/members_connect';
import { AdminPermissionService } from '@chatto/api-types/admin/v1/permissions_connect';
import { PermissionDecisionLevel } from '@chatto/api-types/admin/v1/permissions_pb';
import {
  createLocalRoleAPI,
  supportsScopedRoleAssignments,
  type LocalRoleTarget
} from '../localRoles.js';
import { fakeServer, mockService, receivedRequest } from '../../testing/fakeServer.js';

const users = mockService(AdminUserService);
const permissions = mockService(AdminPermissionService);
const api = createLocalRoleAPI(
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
    users.assignLocalRole.mockImplementation(reject);
    users.revokeLocalRole.mockImplementation(reject);
    users.getUserLocalRoleAssignments.mockImplementation(reject);
    permissions.explainLocalPermissions.mockImplementation(reject);
    await expect(api.assignLocalRole('u', 'owner', thread)).rejects.toMatchObject({
      code: Code.Unimplemented
    });
    await expect(api.revokeLocalRole('u', 'owner', thread)).rejects.toMatchObject({
      code: Code.Unimplemented
    });
    await expect(api.getLocalRoleAssignments('u', room)).rejects.toMatchObject({
      code: Code.Unimplemented
    });
    await expect(api.explainLocalPermissions('u', room)).rejects.toMatchObject({
      code: Code.Unimplemented
    });
    expect(users.assignRole).not.toHaveBeenCalled();
    expect(users.revokeRole).not.toHaveBeenCalled();
    expect(users.getUserRoleAssignments).not.toHaveBeenCalled();
    expect(permissions.explainPermissions).not.toHaveBeenCalled();
  });

  it.each([group, room, thread])(
    'preserves the complete $tier key across commands and reads',
    async (target: LocalRoleTarget) => {
      users.assignLocalRole.mockReturnValue({});
      users.revokeLocalRole.mockReturnValue({});
      await api.assignLocalRole('u', 'owner', target);
      await api.revokeLocalRole('u', 'owner', target);
      const assignment = receivedRequest(users.assignLocalRole)?.assignment;
      expect(assignment?.roleName).toBe('owner');
      expect(receivedRequest(users.revokeLocalRole)).toMatchObject({ userId: 'u', assignment });
      users.getUserLocalRoleAssignments.mockImplementation(({ userId, target }) => ({
        assignments: {
          userId,
          target,
          roleNames: ['owner'],
          assignableRoleNames: ['helper'],
          revocableRoleNames: ['owner']
        }
      }));
      expect(await api.getLocalRoleAssignments('u', target)).toEqual({
        userId: 'u',
        target,
        roleNames: ['owner'],
        assignableRoleNames: ['helper'],
        revocableRoleNames: ['owner']
      });
      users.listLocalRoleAssignments.mockReturnValue({
        assignments: [{ userId: 'u', assignment }],
        page: { totalCount: 4n, hasMore: true }
      });
      expect(
        await api.listLocalRoleAssignments({ userId: 'u', roleName: 'owner', target }, page)
      ).toEqual({
        assignments: [{ userId: 'u', roleName: 'owner', target }],
        totalCount: 4,
        hasMore: true
      });
      expect(receivedRequest(users.listLocalRoleAssignments)).toMatchObject({
        userId: 'u',
        roleName: 'owner',
        target: assignment?.target,
        page
      });
      expect(users.getMember).not.toHaveBeenCalled();
    }
  );

  it('keeps covering assignments separate from the permission decision level', async () => {
    permissions.explainLocalPermissions.mockImplementation(({ target }) => ({
      explanations: [{ permission: 'message.post', decidedAt: PermissionDecisionLevel.SERVER }],
      assignments: [
        { roleName: 'helper', assignedOnServer: true, localTargets: target ? [target] : [] }
      ]
    }));
    const result = await api.explainLocalPermissions('u', room);
    expect(result.assignments).toEqual([
      { roleName: 'helper', assignedOnServer: true, localTargets: [room] }
    ]);
    expect(result.explanations[0]?.decidedAt).toBe(PermissionDecisionLevel.SERVER);
  });

  it('rejects missing filters, targets and mismatched responses', async () => {
    await expect(api.listLocalRoleAssignments({}, page)).rejects.toThrow('filter');
    await expect(
      api.assignLocalRole('u', 'owner', { ...thread, threadRootEventId: '' })
    ).rejects.toThrow('target');
    await expect(api.revokeLocalRole('u', 'owner', { ...group, groupId: '' })).rejects.toThrow(
      'target'
    );
    await expect(api.getLocalRoleAssignments('u', { ...room, roomId: '' })).rejects.toThrow(
      'target'
    );
    expect(users.assignLocalRole).not.toHaveBeenCalled();
    expect(users.revokeLocalRole).not.toHaveBeenCalled();
    users.getUserLocalRoleAssignments.mockReturnValue({
      assignments: { userId: 'u', target: { target: { case: 'roomId', value: 'other' } } }
    });
    await expect(api.getLocalRoleAssignments('u', room)).rejects.toThrow('mismatched');
    users.listLocalRoleAssignments
      .mockReturnValueOnce({ assignments: [{ userId: 'u' }] })
      .mockReturnValueOnce({
        assignments: [{ userId: 'u', assignment: { roleName: 'owner', target: {} } }]
      });
    await expect(api.listLocalRoleAssignments({ roleName: 'owner' }, page)).rejects.toThrow(
      'Incomplete'
    );
    await expect(api.listLocalRoleAssignments({ userId: 'u' }, page)).rejects.toThrow(
      'unsupported'
    );
  });
});
