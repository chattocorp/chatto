<!-- @component Lists only the current viewer's protected assignment keys while the picker is open. -->
<script lang="ts">
  import { createPrivilegedModeAPI } from '@chatto/client/api/viewer';
  import { LocalRoleAssignment } from '@chatto/api-types/api/v1/role_assignments_pb';
  import { m } from '$lib/i18n/messages';
  import { createInfiniteQuery } from '$lib/query/client';
  import { serverSessionQueryRoot } from '$lib/query/keys';
  import { flattenUniquePages, nextOffset } from '$lib/query/pagination';
  import { useLoadMoreWhenVisible } from '$lib/hooks/useLoadMoreWhenVisible.svelte';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { LoadingDots, Hint } from '$lib/ui';
  import { Button, Checkbox } from '$lib/ui/form';
  import { errorMessage } from '$lib/utils/errorMessage';

  let {
    selected = $bindable(),
    roleDisplayName,
    disabled,
    full
  }: {
    selected: LocalRoleAssignment[];
    roleDisplayName: (role: string) => string | undefined;
    disabled: boolean;
    full: boolean;
  } = $props();
  const scope = useServerScope();
  const projection = scope.store.projection;
  const query = createInfiniteQuery(() => ({
    queryKey: [...serverSessionQueryRoot(scope), 'privileged-assignments'],
    initialPageParam: 0,
    queryFn: ({ pageParam, signal }) =>
      scope.connection.getAPI(createPrivilegedModeAPI).listAssignments(pageParam, 50, { signal }),
    getNextPageParam: (page, _pages, offset) =>
      nextOffset(page.hasMore, page.assignments.length, offset),
    gcTime: 0,
    refetchOnWindowFocus: false
  }));
  const loaded = $derived(
    flattenUniquePages(
      query.data,
      (page) => page.assignments,
      (item) => item.toJsonString()
    )
  );
  // Keep a checked row visible after a refetch removes it. Only the user
  // can remove a key from the selection before confirming the request.
  const assignments = $derived.by(() => {
    const keys = new Set(loaded.map((item) => item.toJsonString()));
    return [...loaded, ...selected.filter((item) => !keys.has(item.toJsonString()))];
  });
  const rows = $derived(
    assignments.flatMap((assignment) => {
      const target = label(assignment);
      return target ? [{ assignment, target }] : [];
    })
  );
  const loadMore = useLoadMoreWhenVisible({
    getCursor: () => (query.hasNextPage ? (query.data?.pages.length ?? 0) : null),
    hasError: () => query.isError,
    loadMore: async () => {
      await query.fetchNextPage();
    }
  });

  // Use only visible names. A thread assignment grants no access to its root text.
  function label(assignment: LocalRoleAssignment) {
    const target = assignment.target?.target;
    if (!assignment.roleName || !target?.value) return;
    const owner = assignment.roleName === 'owner';
    switch (target?.case) {
      case 'groupId':
        return {
          scope: owner ? m('chat.role_scope.group_owner') : m('chat.role_scope.group'),
          name:
            projection.roomGroups.find((group) => group.id === target.value)?.name || target.value
        };
      case 'roomId':
        return {
          scope: owner ? m('chat.role_scope.room_owner') : m('chat.role_scope.room'),
          name: roomName(target.value)
        };
      case 'thread':
        if (!target.value.roomId || !target.value.threadRootEventId) return;
        return {
          scope: owner ? m('chat.role_scope.thread_owner') : m('chat.role_scope.thread'),
          name: roomName(target.value.roomId),
          root: target.value.threadRootEventId
        };
    }
  }
  function roomName(id: string) {
    const name = projection.rooms.get(id)?.room?.name;
    return name ? '#' + name : id;
  }
</script>

{#each rows as { assignment, target }, index (assignment.toJsonString())}
  {@const roleLabel = roleDisplayName(assignment.roleName)}
  {@const checked = selected.some((item) => LocalRoleAssignment.equals(item, assignment))}
  <Checkbox
    id={`privileged-assignment-${index}`}
    {checked}
    disabled={disabled || (full && !checked)}
    onCheckedChange={(value) => {
      selected = value
        ? [...selected, assignment]
        : selected.filter((item) => !LocalRoleAssignment.equals(item, assignment));
    }}
  >
    <span class="wrap-anywhere">
      {target.scope}
      {#if assignment.roleName !== 'owner'}
        · <bdi>{roleLabel || assignment.roleName}</bdi>
        {#if roleLabel && roleLabel !== assignment.roleName}
          <bdi class="ms-1 text-muted">{assignment.roleName}</bdi>
        {/if}
      {/if}
      · <bdi>{target.name}</bdi>
      {#if target.root}
        · <bdi dir="ltr">{target.root}</bdi>{/if}
    </span>
  </Checkbox>
{/each}
{#if query.isError}
  <Hint tone="warning">{errorMessage(query.error)}</Hint>
  <Button
    variant="secondary"
    onclick={() => (query.isFetchNextPageError ? query.fetchNextPage() : query.refetch())}
    >{m('common.retry')}</Button
  >
{:else if query.isPending || query.hasNextPage}
  <div {@attach loadMore}><LoadingDots class="h-8 w-full" /></div>
{:else if !rows.length}
  <Hint>{m('chat.privileged_mode.empty_local')}</Hint>
{/if}
