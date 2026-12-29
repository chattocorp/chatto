<!-- @component Local roles use their own access check and need no management details. -->
<script lang="ts">
  import { page } from '$app/state';
  import RoleAssignments from '$lib/components/rbac/RoleAssignments.svelte';
</script>

<RoleAssignments target={{ tier: 'group', groupId: page.params.groupId! }} />
