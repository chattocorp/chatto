/** Exact role keys shared by administration and Shield Mode. */
import {
  RoleAssignmentScope as WireScope,
  RoleAssignment as WireAssignment
} from '@chatto/api-types/api/v1/role_assignments_pb';

/** The assignment covers one group, grouped room or thread. */
export type RoleAssignmentScope =
  | { tier: 'group'; groupId: string }
  | { tier: 'room'; roomId: string }
  | { tier: 'thread'; roomId: string; threadRootEventId: string };

/** A missing scope means the whole server. */
export type RoleAssignment = { roleName: string; scope?: RoleAssignmentScope };

/** Stable identity for lists and selections, including both thread IDs. */
export function assignmentKey({ roleName, scope }: RoleAssignment) {
  return JSON.stringify([
    roleName,
    scope?.tier,
    scope?.tier === 'group' ? scope.groupId : scope?.roomId,
    scope?.tier === 'thread' ? scope.threadRootEventId : undefined
  ]);
}

/** Preserve presence. Invalid scopes must not become server assignments. */
export function encodeScope(target: RoleAssignmentScope): WireScope {
  switch (target.tier) {
    case 'group':
      if (target.groupId)
        return new WireScope({ target: { case: 'groupId', value: target.groupId } });
      break;
    case 'room':
      if (target.roomId) return new WireScope({ target: { case: 'roomId', value: target.roomId } });
      break;
    case 'thread':
      if (target.roomId && target.threadRootEventId)
        return new WireScope({
          target: {
            case: 'thread',
            value: { roomId: target.roomId, threadRootEventId: target.threadRootEventId }
          }
        });
  }
  throw new Error('Invalid role assignment target');
}

/** Reject unsupported or incomplete scopes. */
export function decodeScope(input: WireScope | undefined): RoleAssignmentScope {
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
  throw new Error('Missing or unsupported role assignment target');
}

/** Encode one complete assignment for the selected scope. */
export function encodeAssignment(a: RoleAssignment) {
  if ('scope' in a && a.scope === undefined) throw new Error('Invalid role scope');
  if (!a.roleName) throw new Error('Missing role name');
  return new WireAssignment({
    roleName: a.roleName,
    scope: a.scope === undefined ? undefined : encodeScope(a.scope)
  });
}

/** Keep an absent scope distinct from an unknown oneof. */
export function decodeAssignment(a: WireAssignment | undefined): RoleAssignment {
  if (!a?.roleName) throw new Error('Incomplete role assignment');
  return a.scope === undefined
    ? { roleName: a.roleName }
    : { roleName: a.roleName, scope: decodeScope(a.scope) };
}

/** Accept legacy names only at a client entry point. */
export function asRoleAssignment(item: RoleAssignment | string): RoleAssignment {
  return typeof item === 'string' ? { roleName: item } : item;
}
