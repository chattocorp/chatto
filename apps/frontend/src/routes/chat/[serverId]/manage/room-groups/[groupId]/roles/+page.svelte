<!-- @component Local roles use their own access check and need no management details. -->
<script lang="ts">
  import { page } from '$app/state';
  import LocalRoleAssignments from '$lib/components/rbac/LocalRoleAssignments.svelte';
</script>

<LocalRoleAssignments target={{ tier: 'group', groupId: page.params.groupId! }} />
