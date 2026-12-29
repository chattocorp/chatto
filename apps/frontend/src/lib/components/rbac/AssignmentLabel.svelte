<!-- @component The exact assignment key. Names come only from the visible directory. -->
<script lang="ts">
  import type { RoleAssignmentScope } from '@chatto/client/api/roleAssignments';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { assignmentLabel, serverRoleLabel } from './roleScope';
  import { m } from '$lib/i18n/messages';
  let {
    target,
    roleName,
    displayName
  }: { target?: RoleAssignmentScope; roleName?: string; displayName?: string } = $props();
  const scope = useServerScope();
  const label = $derived(target ? assignmentLabel(scope, target, roleName) : null);
</script>

<span class="wrap-anywhere">
  {#if label}
    {label.scope} · <bdi>{label.name}</bdi>{#if label.root}
      · <bdi dir="ltr">{label.root}</bdi>{/if}
  {:else}
    {roleName === 'owner' ? serverRoleLabel(roleName) : m('chat.role_scope.server')}
  {/if}
  {#if roleName && roleName !== 'owner'}
    · <bdi>{displayName || roleName}</bdi>{#if displayName && displayName !== roleName}
      <span class="text-muted">&nbsp;(<bdi dir="ltr">@{roleName}</bdi>)</span>{/if}
  {/if}
</span>
