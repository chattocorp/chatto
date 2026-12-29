<!--
@component

Server role assignments and visible local assignments of a human member.
-->
<script lang="ts">
  import type { RoleAssignment } from '@chatto/client/api/roleAssignment';
  import RoleAssignmentRoster from '$lib/components/rbac/RoleAssignmentRoster.svelte';
  import { errorMessage } from '$lib/utils/errorMessage';
  import type { AdminRoleMutationResult } from '$lib/api/adminUsers';
  import { m } from '$lib/i18n/messages';
  import { adminQueryKeys } from '$lib/query/admin';
  import { createMutation, queryClient } from '$lib/query/client';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { Hint } from '$lib/ui';
  import { FormError } from '$lib/ui/form';
  import MemberRoleAssignments from '../../MemberRoleAssignments.svelte';
  import { useMemberDetail, type MemberMutationScope } from '../../memberDetailContext';

  const serverScope = useServerScope();
  const detail = useMemberDetail();
  let roleError = $state<{ targetKey: string; message: string } | null>(null);
  const visibleRoleError = $derived(
    roleError?.targetKey === detail.userId ? roleError.message : null
  );

  type RoleMutationVariables = MemberMutationScope & {
    assignment: RoleAssignment;
    assign: boolean;
  };

  const roleMutation = createMutation(() => ({
    mutationFn: ({ api, userId: targetUserId, assignment, assign }: RoleMutationVariables) =>
      assign ? api.assignRole(targetUserId, assignment) : api.revokeRole(targetUserId, assignment)
  }));

  async function toggleMemberRole(assignment: RoleAssignment, assign: boolean): Promise<boolean> {
    const target = detail.mutationScope();
    if (!target || (roleMutation.isPending && detail.isCurrentTarget(roleMutation.variables)))
      return false;
    const targetKey = detail.userId;
    roleError = null;

    let result: AdminRoleMutationResult;
    try {
      result = await roleMutation.mutateAsync({ ...target, assignment, assign });
    } catch (error) {
      if (detail.isCurrentTarget(target)) {
        roleError = {
          targetKey,
          message: errorMessage(error, m('admin.members.role_update_failed'))
        };
      }
      return false;
    }
    if (!detail.isCurrentTarget(target) || !result.changed) return false;

    if (result.member) {
      detail.updateCachedMember(target, () => result.member!);
    } else {
      await queryClient.invalidateQueries({ queryKey: target.queryKey, exact: true });
      if (detail.isCurrentTarget(target) && detail.loadError) {
        roleError = {
          targetKey,
          message: errorMessage(detail.loadError, m('admin.members.load_failed'))
        };
      }
    }

    detail.invalidateMemberLists(target);
    void queryClient.invalidateQueries({
      queryKey: adminQueryKeys.userPermissions(target, target.userId),
      exact: true
    });
    detail.invalidateRole(target, assignment.roleName);
    return detail.isCurrentTarget(target);
  }

  const updatingRole = $derived(
    roleMutation.isPending && detail.isCurrentTarget(roleMutation.variables)
      ? (roleMutation.variables?.assignment.roleName ?? null)
      : null
  );
</script>

{#if detail.isBot}
  <Hint tone="danger">{m('ui.access_denied.message')}</Hint>
{:else}
  {#if visibleRoleError}
    <FormError error={visibleRoleError} />
  {/if}
  {#key detail.userId}
    <MemberRoleAssignments
      details={detail.details}
      isSelf={detail.isSelf}
      serverId={serverScope.serverId}
      {updatingRole}
      {toggleMemberRole}
    />
    {#if serverScope.store.serverInfo?.supportsScopedRoleAssignments}
      <RoleAssignmentRoster filter={{ userId: detail.userId }} />
    {/if}
  {/key}
{/if}
