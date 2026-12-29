/** Role management for one connection. Always keep the exact assignment on retry. */
import { AdminUserService } from '@chatto/api-types/admin/v1/members_connect';
import { AdminPermissionService } from '@chatto/api-types/admin/v1/permissions_connect';
import { RoleAssignmentScope as WireScope } from '@chatto/api-types/api/v1/role_assignments_pb';
import { createChattoClient, type ConnectAPIConfig } from './connect.js';
import type { PublicServerFeature } from './server.js';
import {
  encodeScope,
  encodeAssignment,
  decodeAssignment,
  type RoleAssignmentScope,
  type RoleAssignment
} from './roleAssignment.js';
export type { RoleAssignmentScope, RoleAssignment } from './roleAssignment.js';

/** One assignment and its holder, without account details. */
export type RoleAssignmentMember = RoleAssignment & { userId: string };
export type UserRoleAssignments = {
  userId: string;
  scope?: RoleAssignmentScope;
  roleNames: string[];
  assignableRoleNames: string[];
  revocableRoleNames: string[];
};
/** Supply one or more exact filters. A room excludes its threads. */
export type RoleAssignmentFilter = {
  userId?: string;
  roleName?: string;
  scope?: RoleAssignmentScope;
  scopedOnly?: boolean;
};

type Options = { signal?: AbortSignal };

/** Check the current, unfiltered feature list. A different replica may still reject an RPC. */
export function supportsScopedRoleAssignments(
  features: readonly Pick<PublicServerFeature, 'id'>[] | undefined
): boolean {
  return features?.some((feature) => feature.id === 'scopedRoleAssignments') ?? false;
}

// 0.6 ignores assignment. An empty legacy name then forces rejection.
function changeRequest(userId: string, a: RoleAssignment) {
  const assignment = encodeAssignment(a);
  return assignment.scope === undefined
    ? { userId, roleName: assignment.roleName }
    : { userId, assignment };
}

/** Read and change role assignments without reading private account data. */
export function createRoleAssignmentAPI(config: ConnectAPIConfig) {
  const users = createChattoClient(AdminUserService, config);
  const permissions = createChattoClient(AdminPermissionService, config);
  return {
    async getUserRoleAssignments(
      userId: string,
      scope?: RoleAssignmentScope,
      options: Options = {}
    ): Promise<UserRoleAssignments> {
      const key = scope === undefined ? undefined : encodeScope(scope);
      const { assignments: a } = await users.getUserRoleAssignments(
        { userId, scope: key },
        options
      );
      if (!a) throw new Error('role assignment response did not include assignment state');
      if (a.userId !== userId || !WireScope.equals(key, a.scope))
        throw new Error('mismatched assignment scope');
      return {
        userId,
        scope,
        roleNames: a.roleNames,
        assignableRoleNames: a.assignableRoleNames,
        revocableRoleNames: a.revocableRoleNames
      };
    },
    /** Only visible assignments contribute to the total and offsets. */
    async listRoleAssignments(
      filter: RoleAssignmentFilter,
      page: { limit: number; offset: number },
      options: Options = {}
    ) {
      if (!filter.userId && !filter.roleName && filter.scope === undefined)
        throw new Error('A role assignment filter is required');
      const key = filter.scope === undefined ? undefined : encodeScope(filter.scope);
      const { assignments, page: info } = await users.listRoleAssignments(
        { ...filter, scope: key, page },
        options
      );
      return {
        assignments: assignments.map(({ userId, assignment }): RoleAssignmentMember => {
          if (!userId) throw new Error('Incomplete role assignment');
          const a = decodeAssignment(assignment);
          if (
            (filter.scopedOnly && !a.scope) ||
            (key && !key.equals(assignment?.scope)) ||
            (filter.userId && filter.userId !== userId) ||
            (filter.roleName && filter.roleName !== a.roleName)
          )
            throw new Error('mismatched assignment filter');
          return { userId, ...a };
        }),
        totalCount: Number(info?.totalCount ?? 0),
        hasMore: info?.hasMore ?? false
      };
    },
    async assignRole(userId: string, assignment: RoleAssignment, options: Options = {}) {
      return users.assignRole(changeRequest(userId, assignment), options);
    },
    async revokeRole(userId: string, assignment: RoleAssignment, options: Options = {}) {
      return users.revokeRole(changeRequest(userId, assignment), options);
    },
    /** Keep the assignment sources separate from the permission decision levels. */
    async explainPermissions(userId: string, scope?: RoleAssignmentScope, options: Options = {}) {
      const key = scope === undefined ? undefined : encodeScope(scope);
      const result = await permissions.explainPermissions(
        { userId, assignmentScope: key },
        options
      );
      if (!WireScope.equals(key, result.assignmentScope))
        throw new Error('mismatched explanation scope');
      return {
        explanations: result.explanations,
        assignments: result.assignments.map(decodeAssignment)
      };
    }
  };
}
export type RoleAssignmentAPI = ReturnType<typeof createRoleAssignmentAPI>;
