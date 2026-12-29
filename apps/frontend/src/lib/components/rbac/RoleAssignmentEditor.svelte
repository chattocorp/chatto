<!-- @component Edit only explicit roles at one scope. Inherited roles never drive a checkbox. -->
<script lang="ts">
  import { resolve } from '$app/paths';
  import type { RoleAssignment, RoleAssignmentScope } from '@chatto/client/api/roleAssignment';
  import { m } from '$lib/i18n/messages';
  import { Checkbox } from '$lib/ui/form';
  import { serverIdToSegment } from '$lib/navigation';
  import { serverRoleLabel } from './roleScope';
  import AssignmentLabel from './AssignmentLabel.svelte';
  let {
    roles,
    roleNames,
    assignable,
    revocable,
    target,
    id,
    change,
    disabled,
    isSelf = false,
    updatingRole,
    editServerId
  }: {
    roles: { name: string; displayName: string; requiresShieldMode?: boolean }[];
    roleNames: string[];
    assignable: string[] | null;
    revocable: string[] | null;
    target?: RoleAssignmentScope;
    id?: string;
    change: (assignment: RoleAssignment, assign: boolean) => void;
    disabled: boolean;
    isSelf?: boolean;
    updatingRole?: string | null;
    editServerId?: string;
  } = $props();
</script>

<div class="flex flex-col gap-2">
  {#each roles as role, index (role.name)}
    {@const implicit = role.name === 'everyone'}
    {@const assigned = implicit || roleNames.includes(role.name)}
    {@const updating = updatingRole === role.name}
    {@const protectedSelf = isSelf && assigned && (role.name === 'admin' || role.name === 'owner')}
    {@const limits = assigned ? revocable : assignable}
    {@const permitted = limits === null || limits.includes(role.name)}
    {@const tooltip = implicit
      ? m('admin.members.implicit_role_tooltip')
      : protectedSelf
        ? m('admin.members.cannot_revoke_own_role', { role: role.displayName })
        : !permitted
          ? m('ui.access_denied.message')
          : undefined}
    <div class="flex items-center gap-3">
      <div class="min-w-0 flex-1" title={tooltip}>
        <Checkbox
          id={target ? id + '-' + index : 'role-assignment-' + role.name}
          checked={assigned}
          disabled={disabled || implicit || protectedSelf || updating || !permitted}
          loading={updating}
          description={implicit
            ? target
              ? m('chat.role_scope.implicit')
              : m('admin.members.implicit_all_members')
            : target && role.requiresShieldMode
              ? m('chat.role_scope.protected')
              : undefined}
          onCheckedChange={(checked) =>
            change(
              target ? { roleName: role.name, scope: target } : { roleName: role.name },
              checked
            )}
        >
          {#if !target}{serverRoleLabel(role.name, role.displayName)}{:else if implicit}<bdi
              >@everyone</bdi
            >{:else}<AssignmentLabel
              {target}
              roleName={role.name}
              displayName={role.displayName}
            />{/if}
        </Checkbox>
      </div>
      {#if editServerId}<a
          class="shrink-0 text-sm link"
          href={resolve('/chat/[serverId]/manage/server/roles/[name]', {
            serverId: serverIdToSegment(editServerId),
            name: role.name
          })}>{m('admin.members.edit')}</a
        >{/if}
    </div>
  {/each}
</div>
