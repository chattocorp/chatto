<!-- @component A role manager can inspect another person's covering assignments and permission decisions. -->
<script lang="ts">
  import { createLocalRoleAPI, type LocalRoleTarget } from '@chatto/client/api/localRoles';
  import {
    PermissionDecision as State,
    PermissionDecisionLevel as Level
  } from '@chatto/api-types/admin/v1/permissions_pb';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { createQuery } from '$lib/query/client';
  import { adminQueryKeys } from '$lib/query/admin';
  import { localRead } from '$lib/query/localRoles.svelte';
  import { m } from '$lib/i18n/messages';
  import { errorMessage } from '$lib/utils/errorMessage';
  import { Hint, LoadingDots } from '$lib/ui';

  import AssignmentLabel from './AssignmentLabel.svelte';
  import { decisionTitle } from './decisionLabels';
  let { target, userId }: { target: LocalRoleTarget; userId: string } = $props();
  const scope = useServerScope();
  let open = $state(false);
  const query = createQuery(() => {
    const key = target,
      user = userId;
    return {
      ...localRead,
      enabled: open,
      queryKey: [...adminQueryKeys.localRoles(scope), 'explain', key, user],
      queryFn: ({ signal }) =>
        scope.connection.getAPI(createLocalRoleAPI).explainLocalPermissions(user, key, { signal })
    };
  });
  function level(value: Level) {
    switch (value) {
      case Level.SERVER:
        return m('chat.role_scope.server');
      case Level.GROUP:
        return m('chat.role_scope.group');
      case Level.ROOM:
        return m('chat.role_scope.room');
      case Level.DM:
        return m('rbac.permissions.level_dm');
      default:
        return '';
    }
  }
  function decision(value: State) {
    return decisionTitle(
      value === State.ALLOW ? 'allow' : value === State.DENY ? 'deny' : 'neutral'
    );
  }
</script>

<button
  type="button"
  class="cursor-pointer self-start link"
  aria-expanded={open}
  onclick={() => (open = !open)}>{m('chat.role_scope.explain')}</button
>
{#if open}
  {#if query.isError}<Hint tone="danger">{errorMessage(query.error)}</Hint>
  {:else if query.isPending}<LoadingDots class="h-8 w-full" />
  {:else if query.data}
    <div class="flex flex-col gap-2">
      <p class="font-medium">{m('admin.members.role_assignments')}</p>
      {#each query.data.assignments as source (source.roleName)}
        {#if source.assignedOnServer}<AssignmentLabel roleName={source.roleName} />{/if}
        {#each source.localTargets as key (JSON.stringify(key))}<AssignmentLabel
            target={key}
            roleName={source.roleName}
          />{/each}
      {/each}
      <p class="mt-2 font-medium">{m('chat.management_nav.permissions')}</p>
      {#each query.data.explanations as item (item.permission)}
        <details class="text-sm wrap-anywhere">
          <summary class="cursor-pointer"
            ><bdi dir="ltr">{item.permission}</bdi> · {item.state === State.ALLOW
              ? m('rbac.permissions.granted')
              : m('rbac.permissions.denied')}</summary
          >
          {#if item.includedByPermission}<p>
              {m('rbac.permissions.included_by', { permission: item.includedByPermission })}
            </p>{/if}
          {#each item.trace as step, index (index)}
            <p class={step.applied ? 'font-semibold' : 'text-muted'}>
              <bdi
                >{step.roleName === '@privileged-mode'
                  ? m('chat.role_scope.protected')
                  : step.roleName === userId
                    ? m('admin.common.user')
                    : step.roleName}</bdi
              >
              {#if level(step.level)}
                · {level(step.level)}{/if} · {decision(step.decision)}
              {#if step.applied}
                · {m('chat.role_scope.winner')}{/if}
            </p>
          {:else}
            <p>{m('rbac.permissions.no_decision')}</p>
          {/each}
        </details>
      {/each}
    </div>
  {/if}
{/if}
