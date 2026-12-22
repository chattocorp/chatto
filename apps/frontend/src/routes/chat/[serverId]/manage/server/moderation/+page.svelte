<script lang="ts">
  import { roomReference } from '$lib/render/roomWording';
  import RoomName from '$lib/components/chat/RoomName.svelte';
  import { RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';
  import AccountName from '$lib/components/users/AccountName.svelte';
  import { flattenUniquePages, nextOffset } from '$lib/query/pagination';
  import { onDestroy } from 'svelte';
  import {
    createRoomCommandAPI,
    type RoomSuspensionSummary,
    type RoomCommandAPI
  } from '@chatto/client/api/rooms';
  import { Panel, DataTable, Hint, PaneContent, PaneHeader, PageTitle } from '$lib/ui';
  import { Button } from '$lib/ui/form';
  import UserAvatar from '$lib/components/UserAvatar.svelte';
  import LiftRoomSuspensionModal from '$lib/components/moderation/LiftRoomSuspensionModal.svelte';
  import { formatDate as formatDateUtil, timeFormatSettingsFor } from '$lib/utils/formatTime';
  import { getLocale } from '$lib/i18n/runtime';
  import { toast } from '$lib/ui/toast';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { adminQueryKeys } from '$lib/query/admin';
  import { createInfiniteQuery, createMutation, queryClient } from '$lib/query/client';
  import { m } from '$lib/i18n/messages';

  const activeLocale = $derived(getLocale());
  const serverScope = useServerScope();
  const PAGE_SIZE = 20;
  const userSettings = $derived(
    timeFormatSettingsFor(serverScope.store.currentUser.user?.settings)
  );

  let scrollContainer = $state<HTMLDivElement>();
  let unbanDialogBan = $state<RoomSuspensionSummary | null>(null);
  let unbanError = $state<string | null>(null);
  let unbanRequest = 0;

  onDestroy(() => {
    unbanRequest += 1;
  });

  const bansQuery = createInfiniteQuery(() => {
    const activeConnection = serverScope.connection;
    return {
      queryKey: adminQueryKeys.suspensions(serverScope),
      queryFn: ({ pageParam, signal }) =>
        activeConnection
          .getAPI(createRoomCommandAPI)
          .listSuspensions({ limit: PAGE_SIZE, offset: pageParam }, { signal }),
      initialPageParam: 0,
      getNextPageParam: (lastPage, _pages, offset) =>
        nextOffset(lastPage.hasMore, lastPage.suspensions.length, offset)
    };
  });

  const bans = $derived(
    flattenUniquePages(
      bansQuery.data,
      (page) => page.suspensions,
      (ban) => ban.id
    )
  );
  const hasMore = $derived(bansQuery.hasNextPage);
  const loading = $derived(bansQuery.isPending);
  const loadingMore = $derived(bansQuery.isFetchingNextPage);
  const error = $derived(bansQuery.isError ? m('admin.moderation.admin_unavailable') : null);

  type UnbanVariables = {
    api: RoomCommandAPI;
    queryKey: ReturnType<typeof adminQueryKeys.suspensions>;
    ban: RoomSuspensionSummary;
    reason: string;
  };

  const unbanMutation = createMutation(() => ({
    mutationFn: ({ api, ban, reason }: UnbanVariables) =>
      api.liftSuspension({ roomId: ban.roomId, userId: ban.userId, reason }),
    onSuccess: (_unbanned, variables) =>
      queryClient.invalidateQueries({ queryKey: variables.queryKey })
  }));

  const unbanningBanId = $derived(
    unbanMutation.isPending ? (unbanMutation.variables?.ban.id ?? null) : null
  );

  async function loadMore() {
    if (loading || loadingMore || !hasMore) return;
    await bansQuery.fetchNextPage();
  }

  function formatDate(value: string | null | undefined): string {
    if (!value) return m('room.moderation.indefinite');
    return formatDateUtil(value, userSettings, activeLocale);
  }

  function openUnbanDialog(ban: RoomSuspensionSummary) {
    unbanRequest += 1;
    unbanDialogBan = ban;
    unbanError = null;
  }

  function isCurrentUnban(request: number): boolean {
    return request === unbanRequest && serverScope.isCurrent();
  }

  async function unban(ban: RoomSuspensionSummary, reason: string) {
    if (unbanMutation.isPending) return;
    const request = ++unbanRequest;
    const activeConnection = serverScope.connection;
    unbanError = null;
    try {
      await unbanMutation.mutateAsync({
        api: activeConnection.getAPI(createRoomCommandAPI),
        queryKey: adminQueryKeys.suspensions(serverScope),
        ban,
        reason
      });
    } catch {
      if (!isCurrentUnban(request)) return;
      unbanError = m('admin.moderation.lift_failed');
      toast.error(unbanError);
      return;
    }
    if (!isCurrentUnban(request)) return;

    toast.success(m('admin.moderation.lift_success'));
    unbanDialogBan = null;
  }

  function closeUnbanDialog() {
    unbanRequest += 1;
    unbanDialogBan = null;
  }
</script>

<PageTitle title={m('admin.common.page_title', { title: m('admin.moderation.title') })} />

<div class="pane-page">
  <PaneHeader title={m('admin.moderation.title')} subtitle={m('admin.moderation.subtitle')} />

  <PaneContent bind:scrollContainer>
    <div class="flex flex-col gap-6">
      {#if error}
        <Hint tone="danger">{error}</Hint>
      {/if}

      <Panel title={m('admin.moderation.suspensions_title')} noPadding>
        <DataTable
          label={m('admin.moderation.suspensions_title')}
          items={bans}
          columns={5}
          loading={loading && bans.length === 0}
          loadingMessage={m('admin.moderation.loading_suspensions')}
          emptyMessage={m('admin.moderation.empty_suspensions')}
          hasMore={hasMore && !error}
          {loadingMore}
          onLoadMore={loadMore}
          loadMoreRoot={scrollContainer}
          loadingMoreMessage={m('ui.data_table.loading_more')}
        >
          {#snippet header()}
            <th class="table-header-cell">{m('admin.common.user')}</th>
            <th class="table-header-cell">{m('admin.common.room')}</th>
            <th class="table-header-cell">{m('common.reason')}</th>
            <th class="table-header-cell">{m('admin.common.expires')}</th>
            <th class="table-header-cell"
              ><span class="sr-only">{m('admin.neighbors.actions')}</span></th
            >
          {/snippet}
          {#snippet row(ban)}
            {@const user = ban.user}
            <td class="min-w-48 px-3 py-2">
              <div class="flex items-center gap-2">
                {#if user}
                  <UserAvatar {user} size="sm" />
                {:else}
                  <div
                    class="flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-surface-emphasized text-muted"
                  >
                    <span class="iconify icon-[uil--user] text-base" aria-hidden="true"></span>
                  </div>
                {/if}
                <div class="min-w-0">
                  <AccountName
                    name={user?.displayName || ban.userId}
                    identity={user}
                    class="font-medium"
                  />
                  <div class="truncate text-xs text-muted">
                    {#if user}@{user.login}{/if}
                  </div>
                </div>
              </div>
            </td>
            <td class="max-w-56 px-3 py-2">
              <div class="truncate">
                {#if ban.room?.format === RoomFormat.CALL || ban.room?.isPrivate}
                  <RoomName
                    name={ban.room.name || m('common.group_conversation')}
                    format={ban.room.format}
                    isPrivate={ban.room.isPrivate}
                    isConversation={ban.room.isConversation}
                    truncate
                  />
                {:else}
                  {ban.room ? roomReference(ban.room.name, ban.room.isConversation) : ban.roomId}
                {/if}
              </div>
            </td>
            <td class="min-w-64 px-3 py-2">
              <div class="line-clamp-2 break-words whitespace-pre-wrap">{ban.reason}</div>
            </td>
            <td class="px-3 py-2 text-muted">
              <div class="whitespace-nowrap">{formatDate(ban.expiresAt)}</div>
            </td>
            <td class="px-3 py-2 text-end">
              <Button
                variant="secondary"
                size="sm"
                loading={unbanningBanId === ban.id}
                loadingText={m('room.moderation.lifting')}
                onclick={() => openUnbanDialog(ban)}
              >
                <span class="iconify icon-[uil--unlock]" aria-hidden="true"></span>
                <span>{m('room.moderation.lift')}</span>
              </Button>
            </td>
          {/snippet}
        </DataTable>
      </Panel>
    </div>
  </PaneContent>
</div>

{#if unbanDialogBan}
  <LiftRoomSuspensionModal
    user={unbanDialogBan.user}
    userId={unbanDialogBan.userId}
    room={unbanDialogBan.room}
    roomId={unbanDialogBan.roomId}
    submitting={unbanningBanId === unbanDialogBan.id}
    error={unbanError}
    onconfirm={(reason) => unban(unbanDialogBan!, reason)}
    onclose={closeUnbanDialog}
  />
{/if}
