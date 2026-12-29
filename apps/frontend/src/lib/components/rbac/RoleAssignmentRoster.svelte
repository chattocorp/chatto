<!-- @component Authorized local assignments for a target, account or role. Only a fixed target allows editing. -->
<script lang="ts">
  import { onDestroy } from 'svelte';
  import { registerAdminUserRemovalListener } from '$lib/query/cacheRegistry';
  import { classifyManagementLoadError } from '$lib/utils/managementLoadError';
  import {
    createRoleAssignmentAPI,
    type RoleAssignmentFilter
  } from '@chatto/client/api/roleAssignments';
  import { createMemberDirectoryAPI } from '@chatto/client/api/memberDirectory';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { createInfiniteQuery } from '$lib/query/client';
  import { adminQueryKeys } from '$lib/query/admin';
  import { assignmentRead, roleCatalog } from '$lib/query/roleAssignments.svelte';
  import { flattenUniquePages, nextOffset } from '$lib/query/pagination';
  import { useLoadMoreWhenVisible } from '$lib/hooks/useLoadMoreWhenVisible.svelte';
  import { m } from '$lib/i18n/messages';
  import { errorMessage } from '$lib/utils/errorMessage';
  import { Panel, Hint, LoadingDots } from '$lib/ui';
  import { Button } from '$lib/ui/form';
  import UserCombobox from '$lib/components/users/UserCombobox.svelte';
  import AssignmentLabel from './AssignmentLabel.svelte';
  import RoleAssignmentDetails from './RoleAssignmentDetails.svelte';
  import RoleAssignmentExplanation from './RoleAssignmentExplanation.svelte';
  let { filter }: { filter: RoleAssignmentFilter } = $props();
  const scope = useServerScope();
  const instance = $props.id();
  const catalog = roleCatalog(scope);
  const roles = $derived(catalog.data?.roles ?? []);
  const names = $derived(new Map(roles.map((role) => [role.name, role.displayName])));
  const target = $derived(filter.scope);
  const inspect = $derived(target && scope.store.permissions.canAdminManageRoles);
  const query = createInfiniteQuery(() => {
    const current = filter;
    return {
      ...assignmentRead,
      queryKey: [...adminQueryKeys.roleAssignments(scope), 'list', current],
      initialPageParam: 0,
      queryFn: async ({ signal, pageParam }) => {
        const result = await scope.connection
          .getAPI(createRoleAssignmentAPI)
          .listRoleAssignments(
            { ...current, scopedOnly: true },
            { offset: pageParam, limit: 30 },
            { signal }
          );
        const ids = [...new Set(result.assignments.map((row) => row.userId))];
        if (!current.userId && ids.length && !signal.aborted)
          await scope.connection.getAPI(createMemberDirectoryAPI).batchGetUsers(ids);
        return result;
      },
      getNextPageParam: (last, _pages, offset) =>
        nextOffset(last.hasMore, last.assignments.length, offset)
    };
  });
  const rows = $derived(
    flattenUniquePages(
      query.data,
      (page) => page.assignments,
      (row) => JSON.stringify(row)
    )
  );
  const loadMore = useLoadMoreWhenVisible({
    getCursor: () => (query.hasNextPage ? (query.data?.pages.length ?? 0) : null),
    hasError: () => query.isError,
    loadMore: async () => {
      await query.fetchNextPage();
    }
  });
  let userId = $state('');
  let text = $state('');
  const users = scope.store.projection.users;
  onDestroy(
    registerAdminUserRemovalListener((server, removed) => {
      if (server === scope.serverId && removed === userId) {
        userId = '';
        text = '';
      }
    })
  );
</script>

{#if target && (query.isSuccess || inspect)}
  <Panel title={m('chat.management_nav.roles')} icon="iconify icon-[uil--shield-check]">
    <div id={instance + '-editor'} tabindex="-1" class="flex flex-col gap-4">
      <AssignmentLabel {target} />
      <UserCombobox
        id={instance + '-member'}
        label={m('common.user_search_placeholder')}
        bind:value={userId}
        bind:text
        humanOnly
        allowFreeform={false}
      />
      {#if userId && !users.isDeleted(userId)}
        {#key userId}
          {#if query.isSuccess}
            {#if catalog.isError}<Hint tone="danger">{errorMessage(catalog.error)}</Hint>
            {:else if catalog.isPending}<LoadingDots class="h-8 w-full" />
            {:else}<RoleAssignmentDetails {target} {userId} {roles} />{/if}
          {/if}
          {#if inspect && userId !== scope.store.viewerId}
            <RoleAssignmentExplanation {target} {userId} />
          {/if}
        {/key}
      {/if}
    </div>
  </Panel>
{/if}
<Panel title={m('chat.role_scope.assignments')} count={query.data?.pages[0]?.totalCount}>
  {#if query.isError && classifyManagementLoadError(query.error).kind === 'access-denied'}
    <Hint>{m('common.error.permission_denied')}</Hint>
  {:else if query.isError}
    <Hint tone="warning">{errorMessage(query.error)}</Hint>
    <Button
      variant="secondary"
      onclick={() => (query.isFetchNextPageError ? query.fetchNextPage() : query.refetch())}
      >{m('common.retry')}</Button
    >
  {:else if query.isPending}
    <LoadingDots class="h-10 w-full" />
  {:else if !rows.length}
    <Hint>{m('chat.privileged_mode.empty_local')}</Hint>
  {:else}
    <ul class="flex flex-col gap-3">
      {#each rows as row (JSON.stringify(row))}
        {@const user = users.view(row.userId)}
        {@const name = user?.login ? user.displayName + ' @' + user.login : row.userId}
        <li class="flex flex-wrap items-center gap-2">
          <div class="min-w-0 flex-1 wrap-anywhere">
            {#if !filter.userId}<bdi class="block font-medium">{name}</bdi>{/if}
            <AssignmentLabel
              target={row.scope}
              roleName={row.roleName}
              displayName={names.get(row.roleName)}
            />
          </div>
          {#if target}
            <Button
              variant="secondary"
              size="compact"
              onclick={() => {
                userId = row.userId;
                text = name;
                document.getElementById(instance + '-editor')?.focus();
              }}>{m('common.edit')}</Button
            >
          {/if}
        </li>
      {/each}
    </ul>
    {#if query.hasNextPage}<div {@attach loadMore}><LoadingDots class="h-8 w-full" /></div>{/if}
  {/if}
</Panel>
