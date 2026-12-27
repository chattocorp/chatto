<!-- @component Manage exact assignments at one verified local target, including threads. -->
<script lang="ts">
  import type { LocalRoleTarget } from '@chatto/client/api/localRoles';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { Hint } from '$lib/ui';
  import { m } from '$lib/i18n/messages';
  import LocalRoleRoster from './LocalRoleRoster.svelte';
  let { target }: { target: LocalRoleTarget } = $props();
  const scope = useServerScope();
</script>

{#if scope.store.serverInfo?.supportsScopedRoleAssignments}
  {#key JSON.stringify(target)}<LocalRoleRoster filter={{ target }} />{/key}
{:else}
  <Hint>{m('ui.access_denied.message')}</Hint>
{/if}
