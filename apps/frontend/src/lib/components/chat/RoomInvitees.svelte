<!-- @component Search human server members before or after a room exists. -->
<script lang="ts">
  import { createMemberDirectoryAPI } from '@chatto/client/api/memberDirectory';
  import { isBotAccount } from '@chatto/client/timeline/accountName';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { createQuery } from '$lib/query/client';
  import { directoryQueryKeys } from '$lib/query/directory';
  import {
    listRoomMemberCandidates,
    ELIGIBLE_ROOM_MEMBER_LIMIT,
    type RoomMemberCandidate
  } from '$lib/query/roomMembers';
  import { Combobox } from '$lib/ui/form';
  import UserAvatar from '$lib/components/UserAvatar.svelte';
  import AccountName from '$lib/components/users/AccountName.svelte';
  import { m } from '$lib/i18n/messages';
  import { errorMessage } from '$lib/utils/errorMessage';
  let {
    isConversation = false,
    roomId = null,
    id,
    label,
    selected = $bindable([]),
    disabled = false,
    excludeId
  }: {
    isConversation?: boolean;
    roomId?: string | null;
    id: string;
    label: string;
    selected?: RoomMemberCandidate[];
    disabled?: boolean;
    /** A DM partner already included in the new conversation. */
    excludeId?: string;
  } = $props();

  const scope = useServerScope();
  let search = $state('');
  const query = createQuery(() => {
    const targetRoomId = roomId;
    const viewerId = scope.store.projectionViewerId;
    const excluded = excludeId;
    const querySearch = search.trim();
    return {
      queryKey: [
        ...(targetRoomId
          ? directoryQueryKeys.eligibleRoomMembers(
              scope,
              targetRoomId,
              querySearch,
              ELIGIBLE_ROOM_MEMBER_LIMIT
            )
          : directoryQueryKeys.users(scope, querySearch, ELIGIBLE_ROOM_MEMBER_LIMIT)),
        'human-invitations',
        viewerId,
        excluded
      ],
      queryFn: ({ signal }) =>
        listRoomMemberCandidates(
          scope.connection.getAPI(createMemberDirectoryAPI),
          targetRoomId,
          querySearch,
          ELIGIBLE_ROOM_MEMBER_LIMIT,
          signal,
          (user) =>
            user.id !== viewerId && user.id !== excluded && !isBotAccount(user) && !user.deactivated
        ),
      enabled: querySearch.length > 0
    };
  });
  const candidates = $derived((query.data ?? []).filter(isActive));
  function isActive(user: RoomMemberCandidate): boolean {
    return !(scope.store.projection.users.get(user.id)?.user?.deactivated ?? user.deactivated);
  }
</script>

<Combobox
  {id}
  {label}
  placeholder={roomId
    ? m('common.user_search_placeholder')
    : selected.length
      ? m('room.create.search_more')
      : m('room.sidebar.search_members_placeholder')}
  multiple
  bind:selectedItems={selected}
  {disabled}
  bind:text={search}
  items={candidates}
  getOptionDisabled={(user) => user.alreadyMember}
  getValue={(user) => user.id}
  getLabel={(user) => user.displayName || user.login}
  loading={query.isFetching}
  error={query.error ? errorMessage(query.error, m('common.action_unavailable')) : undefined}
  allowFreeform={false}
  emptyMessage={m('common.no_users')}
  clearLabel={m('common.clear')}
>
  {#snippet selectedItemLeading({ item: user })}
    <UserAvatar {user} size="xs" useLiveProfile={false} />
  {/snippet}
  {#snippet item({ item: user })}
    <UserAvatar {user} size="sm" useLiveProfile={false} />
    <span class="flex min-w-0 flex-1 flex-col items-start">
      <AccountName name={user.displayName || user.login} identity={user} />
      {#if user.alreadyMember}
        <span class="text-xs text-muted"
          >{m(
            isConversation ? 'room.conversation.already_member' : 'room.invitation.already_member'
          )}</span
        >
      {:else}
        <bdi class="max-w-full truncate text-xs text-muted">@{user.login}</bdi>
      {/if}
    </span>
  {/snippet}
</Combobox>
