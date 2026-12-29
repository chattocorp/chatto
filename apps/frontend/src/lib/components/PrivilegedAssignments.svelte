<!-- @component Lists only the current viewer's protected assignment keys while the picker is open. -->
<script lang="ts">
  import { createPrivilegedModeAPI } from '@chatto/client/api/viewer';
  import { assignmentKey, type RoleAssignment } from '@chatto/client/api/roleAssignment';
  import AssignmentLabel from './rbac/AssignmentLabel.svelte';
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
    availableRoles,
    hasScoped,
    roleDisplayName,
    disabled,
    full
  }: {
    selected: RoleAssignment[];
    availableRoles: string[];
    hasScoped: boolean;
    roleDisplayName: (role: string) => string | undefined;
    disabled: boolean;
    full: boolean;
  } = $props();
  const scope = useServerScope();

  const query = createInfiniteQuery(() => ({
    enabled: hasScoped,
    queryKey: [...serverSessionQueryRoot(scope), 'privileged-assignments'],
    initialPageParam: 0,
    queryFn: ({ pageParam, signal }) =>
      scope.connection.getAPI(createPrivilegedModeAPI).listAssignments(pageParam, 50, { signal }),
    getNextPageParam: (page, _pages, offset) => nextOffset(page.hasMore, page.rawCount, offset),
    gcTime: 0,
    refetchOnWindowFocus: false
  }));
  // Server choices stay available if pagination fails. A checked key
  // remains visible until the user explicitly removes it.
  const rows = $derived.by(() => {
    const loaded = hasScoped
      ? flattenUniquePages(query.data, (page) => page.assignments, assignmentKey)
      : [];
    const choices: RoleAssignment[] = [
      ...availableRoles.map((roleName) => ({ roleName })),
      ...loaded,
      ...selected
    ];
    return [...new Map(choices.map((a) => [assignmentKey(a), a])).values()];
  });
  const loadMore = useLoadMoreWhenVisible({
    getCursor: () => (query.hasNextPage ? (query.data?.pages.length ?? 0) : null),
    hasError: () => query.isError,
    loadMore: async () => {
      await query.fetchNextPage();
    }
  });
</script>

{#each rows as assignment, index (assignmentKey(assignment))}
  {@const roleLabel = roleDisplayName(assignment.roleName)}
  {@const checked = selected.some((item) => assignmentKey(item) === assignmentKey(assignment))}
  <Checkbox
    id={`privileged-assignment-${index}`}
    {checked}
    disabled={disabled || (full && !checked)}
    onCheckedChange={(value) => {
      selected = value
        ? [...selected, assignment]
        : selected.filter((item) => assignmentKey(item) !== assignmentKey(assignment));
    }}
  >
    {#if hasScoped || assignment.scope}
      <AssignmentLabel
        target={assignment.scope}
        roleName={assignment.roleName}
        displayName={roleLabel}
      />
    {:else}
      <bdi>{roleLabel || assignment.roleName}</bdi>
      {#if roleLabel && roleLabel !== assignment.roleName}<bdi class="ms-1 text-muted"
          >{assignment.roleName}</bdi
        >{/if}
    {/if}
  </Checkbox>
{/each}
{#if hasScoped}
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
{/if}
