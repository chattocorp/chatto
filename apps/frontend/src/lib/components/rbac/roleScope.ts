/** Translate assignment scopes without fetching hidden rooms or thread roots. */
import type { RoleAssignmentScope } from '@chatto/client/api/roleAssignments';
import { m } from '$lib/i18n/messages';
import type { ServerScope } from '$lib/state/server/scope.svelte';

export function assignmentLabel(
  scope: ServerScope,
  target: RoleAssignmentScope,
  roleName?: string
) {
  const projection = scope.store.projection;
  const owner = roleName === 'owner';
  if (target.tier === 'group')
    return {
      scope: owner ? m('chat.role_scope.group_owner') : m('chat.role_scope.group'),
      name:
        projection.roomGroups.find((group) => group.id === target.groupId)?.name || target.groupId
    };
  const name = projection.rooms.get(target.roomId)?.room?.name;
  const room = name ? '#' + name : target.roomId;
  if (target.tier === 'thread')
    return {
      scope: owner ? m('chat.role_scope.thread_owner') : m('chat.role_scope.thread'),
      name: room,
      root: target.threadRootEventId
    };
  return { scope: owner ? m('chat.role_scope.room_owner') : m('chat.role_scope.room'), name: room };
}

/** Server assignment labels stay distinct from the reusable role definition. */
export function serverRoleLabel(name: string, displayName?: string) {
  return name === 'owner' ? m('chat.role_scope.server_owner') : displayName || name;
}
