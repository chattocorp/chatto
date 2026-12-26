/** Exact local role operations. A rejected RPC must never become a server-wide write. */
import { AdminUserService } from '@chatto/api-types/admin/v1/members_connect';
import { AdminPermissionService } from '@chatto/api-types/admin/v1/permissions_connect';
import { RoleAssignmentTarget } from '@chatto/api-types/api/v1/role_assignments_pb';
import { createChattoClient, type ConnectAPIConfig } from './connect.js';
import type { PublicServerFeature } from './server.js';

/** The assignment covers one group, grouped room or thread. */
export type LocalRoleTarget =
  | { tier: 'group'; groupId: string }
  | { tier: 'room'; roomId: string }
  | { tier: 'thread'; roomId: string; threadRootEventId: string };

/** A roster row without private account data. */
export type LocalRoleMember = { userId: string; roleName: string; target: LocalRoleTarget };

/** Exact roles and advisory limits. Refetch after an assignment or policy change. */
export type UserLocalRoleAssignments = {
  userId: string;
  target: LocalRoleTarget;
  roleNames: string[];
  assignableRoleNames: string[];
  revocableRoleNames: string[];
};

/** Supply one or more exact filters. A room filter excludes its threads. */
export type LocalRoleFilter = { userId?: string; roleName?: string; target?: LocalRoleTarget };

type Options = { signal?: AbortSignal };

/** Check the current, unfiltered feature list. A different replica may still reject an RPC. */
export function supportsScopedRoleAssignments(
  features: readonly Pick<PublicServerFeature, 'id'>[] | undefined
): boolean {
  return features?.some((feature) => feature.id === 'scopedRoleAssignments') ?? false;
}

function encodeTarget(target: LocalRoleTarget): RoleAssignmentTarget {
  switch (target.tier) {
    case 'group':
      if (target.groupId)
        return new RoleAssignmentTarget({ target: { case: 'groupId', value: target.groupId } });
      break;
    case 'room':
      if (target.roomId)
        return new RoleAssignmentTarget({ target: { case: 'roomId', value: target.roomId } });
      break;
    case 'thread':
      if (target.roomId && target.threadRootEventId)
        return new RoleAssignmentTarget({
          target: {
            case: 'thread',
            value: { roomId: target.roomId, threadRootEventId: target.threadRootEventId }
          }
        });
  }
  throw new Error('Invalid local role target');
}

function decodeTarget(input: RoleAssignmentTarget | undefined): LocalRoleTarget {
  const target = input?.target;
  switch (target?.case) {
    case 'groupId':
      if (target.value) return { tier: 'group', groupId: target.value };
      break;
    case 'roomId':
      if (target.value) return { tier: 'room', roomId: target.value };
      break;
    case 'thread':
      if (target.value.roomId && target.value.threadRootEventId)
        return {
          tier: 'thread',
          roomId: target.value.roomId,
          threadRootEventId: target.value.threadRootEventId
        };
  }
  throw new Error('Missing or unsupported local role target');
}

/** Use only when the server advertises scopedRoleAssignments. Keep errors from the server. */
export function createLocalRoleAPI(config: ConnectAPIConfig) {
  const users = createChattoClient(AdminUserService, config);
  const permissions = createChattoClient(AdminPermissionService, config);
  return {
    /** Return explicit assignments at the requested target and current command limits. */
    async getLocalRoleAssignments(
      userId: string,
      target: LocalRoleTarget,
      options: Options = {}
    ): Promise<UserLocalRoleAssignments> {
      const key = encodeTarget(target);
      const { assignments } = await users.getUserLocalRoleAssignments(
        { userId, target: key },
        options
      );
      if (!assignments || assignments.userId !== userId || !key.equals(assignments.target))
        throw new Error('Missing or mismatched local role assignment state');
      return {
        userId,
        target: decodeTarget(assignments.target),
        roleNames: assignments.roleNames,
        assignableRoleNames: assignments.assignableRoleNames,
        revocableRoleNames: assignments.revocableRoleNames
      };
    },

    /** Read one page. Only assignments the caller can manage contribute to the total. */
    async listLocalRoleAssignments(
      filter: LocalRoleFilter,
      page: { limit: number; offset: number },
      options: Options = {}
    ) {
      if (!filter.userId && !filter.roleName && !filter.target)
        throw new Error('A local role filter is required');
      const { assignments, page: info } = await users.listLocalRoleAssignments(
        {
          userId: filter.userId,
          roleName: filter.roleName,
          target: filter.target && encodeTarget(filter.target),
          page
        },
        options
      );
      return {
        assignments: assignments.map(({ userId, assignment }): LocalRoleMember => {
          if (!userId || !assignment?.roleName) throw new Error('Incomplete local role assignment');
          return { userId, roleName: assignment.roleName, target: decodeTarget(assignment.target) };
        }),
        totalCount: Number(info?.totalCount ?? 0),
        hasMore: info?.hasMore ?? false
      };
    },

    /** Grant exactly one local assignment. Refresh the affected views on success. */
    async assignLocalRole(
      userId: string,
      roleName: string,
      target: LocalRoleTarget,
      options: Options = {}
    ): Promise<void> {
      await users.assignLocalRole(
        { userId, assignment: { roleName, target: encodeTarget(target) } },
        options
      );
    },

    /** Remove only this assignment, preserving all other scopes. */
    async revokeLocalRole(
      userId: string,
      roleName: string,
      target: LocalRoleTarget,
      options: Options = {}
    ): Promise<void> {
      await users.revokeLocalRole(
        { userId, assignment: { roleName, target: encodeTarget(target) } },
        options
      );
    },

    /** Join named trace entries to assignment sources by role name. Requires role.manage. */
    async explainLocalPermissions(userId: string, target: LocalRoleTarget, options: Options = {}) {
      const { explanations, assignments } = await permissions.explainLocalPermissions(
        { userId, target: encodeTarget(target) },
        options
      );
      return {
        explanations,
        assignments: assignments.map(({ roleName, assignedOnServer, localTargets }) => ({
          roleName,
          assignedOnServer,
          localTargets: localTargets.map(decodeTarget)
        }))
      };
    }
  };
}

/** Scoped management operations for one connection. */
export type LocalRoleAPI = ReturnType<typeof createLocalRoleAPI>;
