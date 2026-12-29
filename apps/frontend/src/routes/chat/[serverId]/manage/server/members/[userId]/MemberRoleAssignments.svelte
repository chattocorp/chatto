<script lang="ts">
  import RoleAssignmentEditor from '$lib/components/rbac/RoleAssignmentEditor.svelte';
  import { Panel } from '$lib/ui';
  import { m } from '$lib/i18n/messages';
  import { toast } from '$lib/ui/toast';
  import type { AdminMemberDetails } from '$lib/api/adminUsers';

  type Props = {
    details: AdminMemberDetails;
    isSelf: boolean;
    serverId: string;
    updatingRole: string | null;
    toggleMemberRole: (roleName: string, currentlyHasRole: boolean) => Promise<boolean>;
  };

  let { details, isSelf, serverId, updatingRole, toggleMemberRole }: Props = $props();

  const memberRoles = $derived(details.member?.roles ?? []);

  async function toggleRole(roleName: string, currentlyHasRole: boolean): Promise<void> {
    if (!(await toggleMemberRole(roleName, currentlyHasRole))) return;

    const displayName =
      details.roles.find((role) => role.name === roleName)?.displayName ?? roleName;
    toast.success(
      currentlyHasRole
        ? m('admin.members.removed_role', { role: displayName })
        : m('admin.members.assigned_role', { role: displayName })
    );
  }
</script>

<Panel
  title={m('admin.members.role_assignments') + ' · ' + m('chat.role_scope.server')}
  icon="iconify icon-[uil--shield-check]"
>
  <p class="mb-4 text-sm text-muted">
    {details.viewerCanAssignRoles
      ? m('admin.members.assign_roles_description')
      : m('admin.members.view_roles_description')}
  </p>

  <RoleAssignmentEditor
    roles={details.roles}
    roleNames={memberRoles}
    assignable={details.assignableRoleNames}
    revocable={details.revocableRoleNames}
    disabled={!details.viewerCanAssignRoles}
    {isSelf}
    {updatingRole}
    editServerId={details.viewerCanManageRoles ? serverId : undefined}
    change={(name, assign) => toggleRole(name, !assign)}
  />
</Panel>
