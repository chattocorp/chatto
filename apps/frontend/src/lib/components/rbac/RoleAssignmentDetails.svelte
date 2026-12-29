<!-- @component Edit only one user's explicit roles here. Parent assignments never drive a checkbox. -->
<script lang="ts">
  import {
    createRoleAssignmentAPI,
    type RoleAssignment,
    type RoleAssignmentScope
  } from '@chatto/client/api/roleAssignments';
  import { createMemberDirectoryAPI } from '@chatto/client/api/memberDirectory';
  import type { ServerRole } from '@chatto/client/api/roles';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { createSessionGuard } from '$lib/state/server/sessionGuard.svelte';
  import { createQuery, createMutation } from '$lib/query/client';
  import { adminQueryKeys } from '$lib/query/admin';
  import { assignmentRead, refreshRoleAssignments } from '$lib/query/roleAssignments.svelte';
  import { Hint, LoadingDots, ConfirmDialog } from '$lib/ui';
  import RoleAssignmentEditor from './RoleAssignmentEditor.svelte';
  import { Button } from '$lib/ui/form';
  import { toast } from '$lib/ui/toast';
  import { m } from '$lib/i18n/messages';
  import { classifyManagementLoadError } from '$lib/utils/managementLoadError';
  import { errorMessage } from '$lib/utils/errorMessage';
  import AssignmentLabel from './AssignmentLabel.svelte';

  let {
    target,
    userId,
    roles
  }: { target: RoleAssignmentScope; userId: string; roles: ServerRole[] } = $props();
  const scope = useServerScope();
  const session = createSessionGuard(scope);
  const api = scope.connection.getAPI(createRoleAssignmentAPI);
  const id = $props.id();
  const groupId = $derived(
    target.tier === 'group'
      ? undefined
      : scope.store.projection.rooms.get(target.roomId)?.room?.groupId
  );
  const exact = createQuery(() => {
    const key = target,
      user = userId;
    return {
      ...assignmentRead,
      queryKey: [...adminQueryKeys.roleAssignments(scope), 'exact', key, user],
      queryFn: ({ signal }) => api.getUserRoleAssignments(user, key, { signal })
    };
  });
  const inherited = createQuery(() => {
    const key = target,
      user = userId,
      group = groupId;
    return {
      ...assignmentRead,
      queryKey: [...adminQueryKeys.roleAssignments(scope), 'inherited', key, user, group],
      queryFn: async ({ signal }) => {
        const parents: RoleAssignmentScope[] = [];
        if (group) parents.push({ tier: 'group', groupId: group });
        if (key.tier === 'thread') parents.push({ tier: 'room', roomId: key.roomId });
        const [member] = await scope.connection
          .getAPI(createMemberDirectoryAPI)
          .batchGetUsers([user]);
        const server = member?.roles.filter((name) => name !== 'everyone');
        const local = await Promise.all(
          parents.map(async (parent) => {
            try {
              const result = await api.getUserRoleAssignments(user, parent, { signal });
              return { target: parent, roles: result.roleNames };
            } catch (error) {
              if (signal.aborted || classifyManagementLoadError(error).kind !== 'access-denied')
                throw error;
              return { target: parent, roles: undefined };
            }
          })
        );
        return {
          sources: [{ target: undefined, roles: server }, ...local],
          missingGroup: key.tier !== 'group' && !group
        };
      }
    };
  });
  const hints = $derived(exact.isSuccess ? exact.data : null);
  const names = $derived(new Map(roles.map((role) => [role.name, role.displayName])));
  let confirm = $state.raw<RoleAssignment | null>(null);
  type Change = { user: string; assignment: RoleAssignment; assign: boolean };
  const mutation = createMutation(() => ({
    mutationFn: ({ user, assignment, assign }: Change) =>
      assign ? api.assignRole(user, assignment) : api.revokeRole(user, assignment),
    onSettled: () => refreshRoleAssignments(scope)
  }));
  async function change(assignment: RoleAssignment, assign: boolean, confirmed = false) {
    const { roleName: role, scope: key } = assignment;
    if (!key || key !== target) return;
    if (!hints || mutation.isPending || !scope.store.serverInfo.supportsScopedRoleAssignments)
      return;
    if (
      hints.roleNames.includes(role) === assign ||
      !(assign ? hints.assignableRoleNames : hints.revocableRoleNames).includes(role)
    )
      return;
    if (!assign && userId === scope.store.viewerId && !confirmed) {
      confirm = assignment;
      return;
    }
    confirm = null;
    const snapshot = session.snapshot();
    const user = userId;
    try {
      await mutation.mutateAsync({ user, assignment, assign });
      if (session.isCurrent(snapshot) && userId === user && key === target)
        toast.success(m('common.saved'));
    } catch (error) {
      if (session.isCurrent(snapshot) && userId === user && key === target)
        toast.error(errorMessage(error));
    }
  }
</script>

{#if exact.isError}
  <Hint tone="danger">{errorMessage(exact.error)}</Hint>
  <Button variant="secondary" onclick={() => exact.refetch()}>{m('common.retry')}</Button>
{:else if !hints}
  <LoadingDots class="h-8 w-full" />
{:else}
  <RoleAssignmentEditor
    {roles}
    {target}
    {id}
    {change}
    roleNames={hints.roleNames}
    assignable={hints.assignableRoleNames}
    revocable={hints.revocableRoleNames}
    disabled={mutation.isPending || exact.isFetching}
  />
  {#if confirm && confirm.scope === target}
    {@const assignment = confirm}
    <ConfirmDialog
      title={m('chat.role_scope.remove_self')}
      tone="warning"
      onclose={() => (confirm = null)}
      onconfirm={() => void change(assignment, false, true)}
    >
      <AssignmentLabel
        {target}
        roleName={assignment.roleName}
        displayName={names.get(assignment.roleName)}
      />
    </ConfirmDialog>
  {/if}
  {#if inherited.isError}<Hint>{errorMessage(inherited.error)}</Hint>
    <Button variant="secondary" onclick={() => inherited.refetch()}>{m('common.retry')}</Button>
  {:else if inherited.isPending}<LoadingDots class="h-8 w-full" />
  {:else if inherited.data}
    {@const sources = inherited.data.sources}
    {#if inherited.data.missingGroup || sources.some((source) => !source.roles)}
      <Hint>{m('chat.role_scope.incomplete')}</Hint>
    {/if}
    {#if sources.some((source) => source.roles?.length)}
      <div>
        <p class="mb-1 text-sm font-medium">{m('chat.role_scope.inherited')}</p>
        <ul>
          {#each sources as source (source.target?.tier ?? 'server')}
            {#each source.roles ?? [] as name (name)}
              <li>
                <AssignmentLabel
                  target={source.target}
                  roleName={name}
                  displayName={names.get(name)}
                />
              </li>
            {/each}
          {/each}
        </ul>
      </div>
    {/if}
  {/if}
{/if}
