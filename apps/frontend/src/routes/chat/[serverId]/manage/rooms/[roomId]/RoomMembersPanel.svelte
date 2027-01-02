<script lang="ts">
  import { removeMemberPrompt } from '$lib/render/roomWording';
  import { errorMessage } from '$lib/utils/errorMessage';
  import { accountManagementHref } from '$lib/navigation/accountManagementHref';
  import {
    BOT_ACCOUNT_LABEL,
    accountNameToken,
    isBotAccount
  } from '@chatto/client/timeline/accountName';
  import AccountNameTokens from '$lib/components/users/AccountNameTokens.svelte';
  import AccountName from '$lib/components/users/AccountName.svelte';
  import BotBadge from '$lib/components/users/BotBadge.svelte';
  import { onDestroy } from 'svelte';
  import type { DirectoryMember } from '@chatto/client/api/memberDirectory';
  import { createMemberDirectoryAPI } from '@chatto/client/api/memberDirectory';
  import { createRoomCommandAPI } from '@chatto/client/api/rooms';
  import { DataTable, LoadingDots, Panel, ConfirmDialog, Hint } from '$lib/ui';
  import UserAvatar from '$lib/components/UserAvatar.svelte';
  import PrivateRoomHistoryField from '$lib/components/chat/PrivateRoomHistoryField.svelte';
  import { Button, Combobox } from '$lib/ui/form';
  import { useProjectionEvent } from '$lib/hooks';
  import { toast } from '$lib/ui/toast';
  import { useDebounce } from '$lib/hooks/useDebounce.svelte';
  import { createInfiniteQuery, createMutation, createQuery, queryClient } from '$lib/query/client';
  import { directoryQueryKeys } from '$lib/query/directory';
  import {
    ELIGIBLE_ROOM_MEMBER_LIMIT,
    flattenRoomMembers,
    invalidateEligibleRoomMemberQueries,
    invalidateRoomMemberQueries,
    listEligibleRoomMembers,
    nextRoomMembersPageParam,
    purgeRoomMemberQueries,
    ROOM_MEMBER_MANAGEMENT_PAGE_SIZE,
    roomMembersQueryPage
  } from '$lib/query/roomMembers';
  import { createSessionGuard, type SessionSnapshot } from '$lib/state/servers/sessionGuard.svelte';
  import { useServerScope } from '$lib/state/servers/scope.svelte';
  import { m } from '$lib/i18n/messages';

  let {
    roomId,
    roomName,
    memberNames = false,
    isConversation = false,
    isUniversal,
    isPrivate = false,
    archived,
    canManageMembers,
    scrollRoot
  }: {
    roomId: string;
    roomName: string;
    memberNames?: boolean;
    isConversation?: boolean;
    isUniversal: boolean;
    isPrivate?: boolean;
    archived: boolean;
    canManageMembers: boolean;
    scrollRoot?: HTMLElement;
  } = $props();

  const serverScope = useServerScope();
  const session = createSessionGuard(serverScope);

  const supportsHistory = $derived(
    serverScope.store.serverInfo?.supportsPrivateRoomHistory ?? false
  );
  const canAdd = $derived(!isPrivate || supportsHistory);
  const canShareHistory = $derived(
    isPrivate &&
      (serverScope.store.roomList?.rooms.find((room) => room.id === roomId)
        ?.viewerCanShareHistory ??
        false)
  );
  let includeHistory = $state(false);
  let selectedUser = $state<DirectoryMember | null>(null);
  let selectedUserId = $state('');
  let selectedUserText = $state('');
  let removeCandidate = $state<DirectoryMember | null>(null);
  let activeDirectorySearch = $state('');
  let directoryDebouncePending = $state(false);
  const searchDebounce = useDebounce();

  const canEditMembership = $derived(canManageMembers && !isUniversal && !archived);
  const columns = $derived(canEditMembership ? 3 : 2);

  const membersQuery = createInfiniteQuery(() => {
    const connection = serverScope.connection;
    const targetRoomId = roomId;
    return {
      queryKey: directoryQueryKeys.roomMembers(serverScope, targetRoomId),
      queryFn: async ({ pageParam, signal }) => {
        const page = await connection
          .getAPI(createMemberDirectoryAPI)
          .listRoomMembers(targetRoomId, '', ROOM_MEMBER_MANAGEMENT_PAGE_SIZE, pageParam, {
            signal
          });
        return roomMembersQueryPage(page, pageParam);
      },
      initialPageParam: 0,
      getNextPageParam: (lastPage, _pages, lastPageParam) =>
        nextRoomMembersPageParam(lastPage, lastPageParam)
    };
  });

  const eligibleMembersQuery = createQuery(() => {
    const connection = serverScope.connection;
    const targetRoomId = roomId;
    const search = activeDirectorySearch;
    return {
      queryKey: directoryQueryKeys.eligibleRoomMembers(
        serverScope,
        targetRoomId,
        search,
        ELIGIBLE_ROOM_MEMBER_LIMIT
      ),
      queryFn: ({ signal }) =>
        listEligibleRoomMembers(
          connection.getAPI(createMemberDirectoryAPI),
          targetRoomId,
          search,
          ELIGIBLE_ROOM_MEMBER_LIMIT,
          signal
        ),
      enabled: search.length > 0
    };
  });

  type MemberMutationScope = SessionSnapshot & {
    roomId: string;
    user: DirectoryMember;
  };

  const addMemberMutation = createMutation(() => ({
    mutationFn: (target: MemberMutationScope & { includeHistory: boolean }) =>
      target.connection.getAPI(createRoomCommandAPI).addMember({
        roomId: target.roomId,
        userId: target.user.id,
        ...(target.includeHistory ? { includeHistory: true } : {})
      })
  }));

  const removeMemberMutation = createMutation(() => ({
    mutationFn: (target: MemberMutationScope) =>
      target.connection
        .getAPI(createRoomCommandAPI)
        .removeMember({ roomId: target.roomId, userId: target.user.id })
  }));

  const members = $derived(flattenRoomMembers(membersQuery.data));
  const totalCount = $derived(membersQuery.data?.pages.at(-1)?.totalCount ?? 0);
  const hasMore = $derived(membersQuery.hasNextPage);
  const loading = $derived(membersQuery.isPending);
  const loadingMore = $derived(membersQuery.isFetchingNextPage);
  const loadError = $derived(membersQuery.error ? errorMessage(membersQuery.error) : null);
  const directoryResults = $derived(
    activeDirectorySearch && !directoryDebouncePending
      ? (eligibleMembersQuery.data ?? []).filter(
          (user) =>
            !(
              serverScope.store.projection.users.get(user.id)?.user?.deactivated ?? user.deactivated
            )
        )
      : []
  );
  const directoryLoading = $derived(
    directoryDebouncePending || (!!activeDirectorySearch && eligibleMembersQuery.isFetching)
  );
  const directoryError = $derived(
    eligibleMembersQuery.error ? errorMessage(eligibleMembersQuery.error) : null
  );
  const addingUserId = $derived(
    addMemberMutation.isPending && isCurrentTarget(addMemberMutation.variables)
      ? (addMemberMutation.variables?.user.id ?? null)
      : null
  );
  const removingUserId = $derived(
    removeMemberMutation.isPending && isCurrentTarget(removeMemberMutation.variables)
      ? (removeMemberMutation.variables?.user.id ?? null)
      : null
  );

  onDestroy(() => searchDebounce.cancel());

  useProjectionEvent((event) => {
    if (event.resource?.case === 'rooms') {
      if (
        !event.replaceResource &&
        !event.removedRoomIds.includes(roomId) &&
        !event.resource.value.rooms.some((room) => room.room?.id === roomId)
      )
        return;
      if (event.resource.value.rooms.some((room) => room.room?.id === roomId)) {
        void invalidateRoomMemberQueries(serverScope, roomId);
      } else {
        session.invalidate();
        clearLocalState();
        purgeRoomMemberQueries(serverScope, roomId);
      }
      return;
    }
    const semantic = event.event?.event;
    if (semantic?.case === 'userAccountDeleted') {
      const userId = semantic.value.userId;
      const affectsSelection = selectedUser?.id === userId;
      const affectsRemoval = removeCandidate?.id === userId;
      const affectsMutation =
        addMemberMutation.variables?.user.id === userId ||
        removeMemberMutation.variables?.user.id === userId;
      if (affectsSelection || affectsRemoval || affectsMutation) session.invalidate();
      if (affectsSelection) clearSelectedUser();
      if (affectsRemoval) removeCandidate = null;
    }
  });

  function memberLabel(member: DirectoryMember): string {
    return `${member.displayName} @${member.login}`;
  }

  function scheduleDirectorySearch(text: string): void {
    selectedUser = null;
    includeHistory = false;
    const search = text.trim();
    searchDebounce.cancel();
    if (!search) {
      activeDirectorySearch = '';
      directoryDebouncePending = false;
      return;
    }
    directoryDebouncePending = true;
    searchDebounce.run(() => {
      activeDirectorySearch = search;
      directoryDebouncePending = false;
    }, 200);
  }

  function clearLocalState(): void {
    searchDebounce.cancel();
    selectedUser = null;
    selectedUserId = '';
    selectedUserText = '';
    includeHistory = false;
    removeCandidate = null;
    activeDirectorySearch = '';
    directoryDebouncePending = false;
  }

  function clearSelectedUser(): void {
    clearLocalState();
  }

  function mutationTarget(user: DirectoryMember): MemberMutationScope {
    return { ...session.snapshot(), roomId, user };
  }

  function isCurrentTarget(target: MemberMutationScope | undefined): boolean {
    return session.isCurrent(target) && target.roomId === roomId;
  }

  async function reconcileMembership(target: MemberMutationScope): Promise<void> {
    await invalidateRoomMemberQueries(target, target.roomId);
    void invalidateEligibleRoomMemberQueries(target, target.roomId);
  }

  async function addSelectedMember(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    if (!selectedUser || !canEditMembership || !canAdd || addingUserId || removingUserId) return;
    const user = selectedUser;
    const target = mutationTarget(user);
    try {
      await addMemberMutation.mutateAsync({
        ...target,
        includeHistory: canShareHistory && includeHistory
      });
      if (!isCurrentTarget(target)) return;
      queryClient.setQueryData<DirectoryMember[]>(
        directoryQueryKeys.eligibleRoomMembers(
          target,
          target.roomId,
          activeDirectorySearch,
          ELIGIBLE_ROOM_MEMBER_LIMIT
        ),
        (current) => current?.filter((candidate) => candidate.id !== user.id)
      );
      await reconcileMembership(target);
      if (!isCurrentTarget(target)) return;
      clearSelectedUser();
      toast.success({
        text: m(isConversation ? 'room.conversation.added' : 'admin.rooms_admin.member_added', {
          name: accountNameToken(0)
        }),
        accounts: [
          { name: user.displayName, identity: { isBot: user.isBot, deleted: user.deleted } }
        ]
      });
    } catch (error) {
      if (!isCurrentTarget(target)) return;
      toast.error(
        m('admin.rooms_admin.add_member_failed', {
          error: errorMessage(error)
        })
      );
    }
  }

  async function confirmRemoveMember(): Promise<void> {
    const user = removeCandidate;
    if (!user || !canEditMembership || addingUserId || removingUserId) return;
    const target = mutationTarget(user);
    try {
      await removeMemberMutation.mutateAsync(target);
      if (!isCurrentTarget(target)) return;
      await reconcileMembership(target);
      if (!isCurrentTarget(target)) return;
      removeCandidate = null;
      toast.success({
        text: m(isConversation ? 'room.conversation.removed' : 'admin.rooms_admin.member_removed', {
          name: accountNameToken(0)
        }),
        accounts: [
          { name: user.displayName, identity: { isBot: user.isBot, deleted: user.deleted } }
        ]
      });
    } catch (error) {
      if (!isCurrentTarget(target)) return;
      toast.error(
        m('admin.rooms_admin.remove_member_failed', {
          error: errorMessage(error)
        })
      );
    }
  }

  async function loadMore(): Promise<void> {
    if (loading || loadingMore || !hasMore) return;
    await membersQuery.fetchNextPage();
  }
</script>

<Panel
  title={m('chat.management_nav.members')}
  icon="iconify icon-[uil--users-alt]"
  count={totalCount}
  layout="flush"
>
  {#if isUniversal}
    <div class="border-b border-border panel-section">
      <Hint>{m('admin.rooms_admin.universal_members_description')}</Hint>
    </div>
  {:else if archived}
    <div class="border-b border-border panel-section">
      <Hint
        >{m(
          isConversation
            ? 'room.conversation.archived_members'
            : 'admin.rooms_admin.archived_members_description'
        )}</Hint
      >
    </div>
  {:else if canManageMembers}
    <form
      class="flex flex-col items-end gap-3 border-b border-border panel-section sm:flex-row"
      onsubmit={addSelectedMember}
    >
      <div class="w-full sm:max-w-md">
        <Combobox
          id="room-member-picker"
          label={m('admin.rooms_admin.add_member')}
          placeholder={m('common.user_search_placeholder')}
          bind:value={selectedUserId}
          bind:text={selectedUserText}
          items={directoryResults}
          getValue={(user) => user.id}
          getLabel={memberLabel}
          loading={directoryLoading}
          error={directoryError ?? undefined}
          allowFreeform={false}
          emptyMessage={m('common.no_users')}
          clearLabel={m('common.clear')}
          ontextchange={scheduleDirectorySearch}
          onselect={(user) => {
            if (selectedUser?.id !== user.id) includeHistory = false;
            selectedUser = user;
          }}
          onclear={clearSelectedUser}
          selectionDescription={isBotAccount(selectedUser) ? BOT_ACCOUNT_LABEL : undefined}
        >
          {#snippet selectionAdornment()}
            {#if isBotAccount(selectedUser)}<BotBadge />{/if}
          {/snippet}
          {#snippet item({ item: user })}
            <UserAvatar {user} size="sm" useLiveProfile={false} />
            <AccountName name={user.displayName} identity={user} />
            <span class="min-w-0 truncate text-muted">@{user.login}</span>
          {/snippet}
        </Combobox>
        {#if isPrivate}
          <div class="mt-3">
            <PrivateRoomHistoryField
              id="room-add-member-history"
              bind:includeHistory
              supported={supportsHistory}
              {canShareHistory}
              disabled={!selectedUser || !!addingUserId}
            />
          </div>
        {/if}
      </div>
      <Button
        type="submit"
        disabled={!canAdd || !selectedUser || !!removingUserId}
        loading={!!addingUserId}
        loadingText={m('admin.rooms_admin.adding_member')}
      >
        {m('admin.rooms_admin.add_member')}
      </Button>
    </form>
  {/if}

  {#if loadError}
    <div class="border-b border-border panel-section">
      <Hint tone="danger">
        <div class="flex flex-wrap items-center justify-between gap-3">
          <span
            >{m(
              isConversation
                ? 'room.conversation.load_members'
                : 'admin.rooms_admin.load_members_failed',
              { error: loadError }
            )}</span
          >
          <Button variant="secondary" size="sm" onclick={() => void membersQuery.refetch()}>
            {m('common.retry')}
          </Button>
        </div>
      </Hint>
    </div>
  {/if}

  {#if loading && members.length === 0}
    <LoadingDots class="m-5 h-32" label={m('admin.members.loading')} />
  {:else}
    <DataTable
      label={m('chat.management_nav.members')}
      items={members}
      {columns}
      emptyMessage={m('admin.members.empty')}
      hasMore={hasMore && !loadError}
      {loadingMore}
      onLoadMore={loadMore}
      loadMoreRoot={scrollRoot}
      loadingMoreMessage={m('admin.members.loading_more')}
    >
      {#snippet header()}
        <th class="table-header-cell">{m('admin.common.user')}</th>
        <th class="table-header-cell">{m('common.username')}</th>
        {#if canEditMembership}
          <th class="table-header-cell text-end">
            <span class="sr-only">{m('admin.rooms_admin.remove_member')}</span>
          </th>
        {/if}
      {/snippet}
      {#snippet row(member)}
        {@const href = accountManagementHref(serverScope.serverId, member, serverScope.store)}
        <td class="px-4 py-3">
          <div class="flex min-w-0 items-center gap-3">
            <UserAvatar user={member} size="sm" useLiveProfile={false} />
            {#if href}
              <a class="data-table-row-link min-w-0" {href}>
                <AccountName
                  name={member.displayName}
                  identity={member}
                  class="font-medium text-text-top"
                />
              </a>
            {:else}
              <AccountName
                name={member.displayName}
                identity={member}
                class="font-medium text-text-top"
              />
            {/if}
          </div>
        </td>
        <td class="px-4 py-3 text-muted">@{member.login}</td>
        {#if canEditMembership}
          <td class="w-0 px-4 py-2 text-end">
            <Button
              size="icon"
              label={m('admin.rooms_admin.remove_member')}
              title={m('admin.rooms_admin.remove_member')}
              variant="danger-ghost"
              disabled={!!addingUserId || !!removingUserId}
              onclick={() => (removeCandidate = member)}
            >
              <span aria-hidden="true" class="iconify icon-[uil--user-minus]"></span>
            </Button>
          </td>
        {/if}
      {/snippet}
    </DataTable>
  {/if}
</Panel>

{#if removeCandidate}
  <ConfirmDialog
    title={m('admin.rooms_admin.remove_member')}
    actionLabel={m('admin.rooms_admin.remove_member')}
    actionIcon="iconify icon-[uil--user-minus]"
    loading={removingUserId === removeCandidate.id}
    onconfirm={() => void confirmRemoveMember()}
    onclose={() => (removeCandidate = null)}
  >
    <AccountNameTokens
      text={removeMemberPrompt(accountNameToken(0), roomName, isConversation, memberNames)}
      accounts={[{ name: removeCandidate.displayName, identity: removeCandidate }]}
    />
  </ConfirmDialog>
{/if}
