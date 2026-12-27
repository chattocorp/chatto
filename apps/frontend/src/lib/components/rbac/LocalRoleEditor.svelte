<!-- @component Edit only one user's explicit roles here. Parent assignments never drive a checkbox. -->
<script lang="ts">
  import { createLocalRoleAPI, type LocalRoleTarget } from '@chatto/client/api/localRoles';
  import { createMemberDirectoryAPI } from '@chatto/client/api/memberDirectory';
  import type { ServerRole } from '@chatto/client/api/roles';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { createSessionGuard } from '$lib/state/server/sessionGuard.svelte';
  import { createQuery, createMutation } from '$lib/query/client';
  import { adminQueryKeys } from '$lib/query/admin';
  import { localRead, refreshLocalRoles } from '$lib/query/localRoles.svelte';
  import { Hint, LoadingDots, ConfirmDialog } from '$lib/ui';
  import { Checkbox, Button } from '$lib/ui/form';
  import { toast } from '$lib/ui/toast';
  import { m } from '$lib/i18n/messages';
  import { classifyManagementLoadError } from '$lib/utils/managementLoadError';
  import { errorMessage } from '$lib/utils/errorMessage';
  import AssignmentLabel from './AssignmentLabel.svelte';

  let { target, userId, roles }: { target: LocalRoleTarget; userId: string; roles: ServerRole[] } =
    $props();
  const scope = useServerScope();
  const session = createSessionGuard(scope);
  const api = scope.connection.getAPI(createLocalRoleAPI);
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
      ...localRead,
      queryKey: [...adminQueryKeys.localRoles(scope), 'exact', key, user],
      queryFn: ({ signal }) => api.getLocalRoleAssignments(user, key, { signal })
    };
  });
  const inherited = createQuery(() => {
    const key = target,
      user = userId,
      group = groupId;
    return {
      ...localRead,
      queryKey: [...adminQueryKeys.localRoles(scope), 'inherited', key, user, group],
      queryFn: async ({ signal }) => {
        const parents: LocalRoleTarget[] = [];
        if (group) parents.push({ tier: 'group', groupId: group });
        if (key.tier === 'thread') parents.push({ tier: 'room', roomId: key.roomId });
        const [member] = await scope.connection
          .getAPI(createMemberDirectoryAPI)
          .batchGetUsers([user]);
        const server = member?.roles.filter((name) => name !== 'everyone');
        const local = await Promise.all(
          parents.map(async (parent) => {
            try {
              const result = await api.getLocalRoleAssignments(user, parent, { signal });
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
  let confirm = $state<string | null>(null);
  type Change = { user: string; key: LocalRoleTarget; role: string; assign: boolean };
  const mutation = createMutation(() => ({
    mutationFn: ({ user, key, role, assign }: Change) =>
      assign ? api.assignLocalRole(user, role, key) : api.revokeLocalRole(user, role, key),
    onSettled: () => refreshLocalRoles(scope)
  }));
  async function change(role: string, assign: boolean, confirmed = false) {
    if (!hints || mutation.isPending || !scope.store.serverInfo.supportsScopedRoleAssignments)
      return;
    if (
      hints.roleNames.includes(role) === assign ||
      !(assign ? hints.assignableRoleNames : hints.revocableRoleNames).includes(role)
    )
      return;
    if (!assign && userId === scope.store.viewerId && !confirmed) {
      confirm = role;
      return;
    }
    confirm = null;
    const snapshot = session.snapshot();
    const user = userId,
      key = target;
    try {
      await mutation.mutateAsync({ user, key, role, assign });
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
  <div class="flex flex-col gap-2">
    {#each roles as role, index (role.name)}
      {@const implicit = role.name === 'everyone'}
      {@const assigned = implicit || hints.roleNames.includes(role.name)}
      {@const permitted =
        !implicit &&
        (assigned ? hints.revocableRoleNames : hints.assignableRoleNames).includes(role.name)}
      <div title={!implicit && !permitted ? m('common.error.permission_denied') : undefined}>
        <Checkbox
          id={id + '-' + index}
          checked={assigned}
          disabled={!permitted || mutation.isPending || exact.isFetching}
          description={implicit
            ? m('chat.role_scope.implicit')
            : role.requiresShieldMode
              ? m('chat.role_scope.protected')
              : undefined}
          onCheckedChange={(checked) => change(role.name, checked)}
        >
          {#if implicit}<bdi>@everyone</bdi>{:else}<AssignmentLabel
              {target}
              roleName={role.name}
              displayName={role.displayName}
            />{/if}
        </Checkbox>
      </div>
    {/each}
  </div>
  {#if confirm}
    {@const role = confirm}
    <ConfirmDialog
      title={m('chat.role_scope.remove_self')}
      tone="warning"
      onclose={() => (confirm = null)}
      onconfirm={() => void change(role, false, true)}
    >
      <AssignmentLabel {target} roleName={role} displayName={names.get(role)} />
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
