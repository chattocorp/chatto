<!-- @component Story-only screen around the real role administration page. -->
<script lang="ts">
  import type { RoleAPI, ServerRole } from '@chatto/client/api/roles';
  import RolesPage from '../../routes/chat/[serverId]/manage/server/roles/+page.svelte';
  import { ownerPermissions } from './fixtures';
  import ServerScreen from './ServerScreen.svelte';

  function role(
    name: string,
    description: string,
    position: number,
    [memberCount, permissionGrantCount, permissionDenialCount]: [number, number, number],
    isSystem = true
  ): ServerRole {
    return {
      name,
      displayName: name[0].toUpperCase() + name.slice(1),
      description,
      isSystem,
      position,
      pingable: !isSystem,
      memberCount,
      permissionGrantCount,
      permissionDenialCount
    };
  }

  const roles = [
    role('owner', 'Full control of the server', 1000, [1, 0, 0]),
    role('admin', 'Manages members, rooms, and settings', 900, [2, 31, 0]),
    role('moderator', 'Keeps conversations friendly', 500, [2, 12, 0]),
    role('contractors', 'External people with limited access', 100, [4, 3, 5], false),
    role('everyone', 'All members of the server', 0, [27, 14, 0])
  ];
  const api: Pick<RoleAPI, 'listAdminRoles'> = {
    listAdminRoles: async () => ({ roles, viewerCanManageRoles: true, viewerCanAssignRoles: true })
  };
</script>

<ServerScreen name="roles" scope={{ api, permissions: ownerPermissions }}>
  <RolesPage />
</ServerScreen>
