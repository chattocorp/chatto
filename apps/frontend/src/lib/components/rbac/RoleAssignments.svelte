<!-- @component Manage exact assignments at one verified local target, including threads. -->
<script lang="ts">
  import type { RoleAssignmentScope } from '@chatto/client/api/roleAssignments';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { Hint } from '$lib/ui';
  import { m } from '$lib/i18n/messages';
  import RoleAssignmentRoster from './RoleAssignmentRoster.svelte';
  let { target }: { target: RoleAssignmentScope } = $props();
  const scope = useServerScope();
</script>

{#if scope.store.serverInfo?.supportsScopedRoleAssignments}
  {#key JSON.stringify(target)}<RoleAssignmentRoster filter={{ scope: target }} />{/key}
{:else}
  <Hint>{m('ui.access_denied.message')}</Hint>
{/if}
