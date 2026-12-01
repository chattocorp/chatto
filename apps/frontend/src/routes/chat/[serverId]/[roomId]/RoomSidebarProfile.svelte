<!--
@component

Displays a user's complete public profile in the room sidebar (the Profile
View): the shared profile header with verified identities, then collapsible
sections for the profile commands (as menu entries), the bio, the details, and
a bot's permissions. Bot management is among the commands for permitted
viewers. The component uses cached user data while it refreshes and updates
shared profile fields as realtime changes arrive.
-->
<script lang="ts">
  import ProfileVerifiedIdentities from '$lib/components/users/ProfileVerifiedIdentities.svelte';
  import ProfileDetails from '$lib/components/users/ProfileDetails.svelte';
  import { useProfileDetails } from '$lib/components/users/profileDetailsQuery.svelte';
  import ProfileHeader from '$lib/components/users/ProfileHeader.svelte';
  import { createUserAPI } from '@chatto/client/api/users';
  import BotOwnerRow from '$lib/components/bots/BotOwnerRow.svelte';
  import BotPermissionSummary from '$lib/components/bots/BotPermissionSummary.svelte';
  import UserBio from '$lib/components/users/UserBio.svelte';
  import { m } from '$lib/i18n/messages';
  import { createQuery } from '$lib/query/client';
  import { serverSessionQueryRoot } from '$lib/query/keys';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { mapOptionalUserSummary, mapUserPresenceView } from '@chatto/client/api/userSummary';
  import {
    getLiveBio,
    getLiveCustomStatus,
    getLiveDisplayName,
    getLiveLogin,
    getLiveTimezone
  } from '$lib/state/userProfiles.svelte';
  import { Hint, InfoRow, LoadingDots, provideMenuContext } from '$lib/ui';
  import UserCommands from '$lib/components/menus/UserCommands.svelte';
  import RoomGroupSection from '$lib/components/chat/RoomGroupSection.svelte';
  import { serverStorageKey } from '@chatto/client/storage/serverStorage';
  import { timeFormatSettingsFor } from '$lib/utils/formatTime';

  let {
    userId,
    onSendMessage,
    onOpenProfile
  }: {
    userId: string;
    onSendMessage?: (userId: string) => void;
    onOpenProfile?: (userId: string) => void;
  } = $props();

  const serverScope = useServerScope();
  // The commands are menu entries outside a menu: plain buttons and links.
  provideMenuContext({ presentation: () => 'floating', containerRole: () => 'group' });
  const viewerSettings = $derived(serverScope.store.currentUser.user?.settings);
  const viewerTimeSettings = $derived(timeFormatSettingsFor(viewerSettings));

  const userQuery = createQuery(() => {
    const connection = serverScope.connection;
    return {
      queryKey: [...serverSessionQueryRoot(serverScope), 'user', userId],
      queryFn: async () => {
        const users = await connection.getAPI(createUserAPI).batchGetUsers([userId]);
        return users[0] ?? null;
      },
      enabled: !!userId,
      staleTime: 30_000,
      refetchInterval: (query) => (query.state.data?.isBot ? 30_000 : false)
    };
  });

  const projectionUser = $derived(serverScope.store.projection.users.get(userId)?.user);
  const baseUser = $derived(mapOptionalUserSummary(projectionUser));
  const loading = $derived(!baseUser && userQuery.isPending);
  const notFound = $derived(!!userId && !loading && !baseUser);
  const displayName = $derived(
    baseUser ? getLiveDisplayName(baseUser.id, baseUser.displayName || baseUser.login) : ''
  );
  const login = $derived(baseUser ? getLiveLogin(baseUser.id, baseUser.login) : '');
  const bio = $derived(baseUser ? getLiveBio(baseUser.id, baseUser.bio ?? null) : null);
  const timezone = $derived(
    baseUser ? getLiveTimezone(baseUser.id, baseUser.timezone ?? null) : null
  );
  const customStatus = $derived(baseUser ? getLiveCustomStatus(baseUser.id, null) : null);
  // Observed presence wins; without it, use the profile's own snapshot value.
  const presence = $derived(
    serverScope.store.presence.get(userId) ?? mapUserPresenceView(projectionUser).presenceStatus
  );
  /** The profile user with live presence, as the header and the commands read it. */
  const profileUser = $derived(baseUser ? { ...baseUser, presenceStatus: presence } : null);
  // Shares the cache entry that ProfileDetails reads, so the section appears with its rows.
  // A deleted user shows no details, so once the profile says so, the read is
  // skipped (an empty ID disables it).
  const details = useProfileDetails(() => (baseUser?.deleted ? '' : userId));
  const hasDetails = $derived(!!timezone || !!details.data?.createdAt);
</script>

<div class="flex min-h-0 flex-1 flex-col overflow-y-auto" data-testid="room-sidebar-profile">
  {#if loading}
    <LoadingDots class="m-4 h-40" />
  {:else if notFound || !baseUser || !profileUser}
    <div class="p-4"><Hint tone="danger">{m('chat.profile.not_found')}</Hint></div>
  {:else}
    <div data-testid="profile-user-card">
      <ProfileHeader
        user={profileUser}
        name={displayName}
        {login}
        {presence}
        {customStatus}
        size="view"
        heading
      >
        {#if !baseUser.isBot && !baseUser.deleted}
          <ProfileVerifiedIdentities {userId} plain />
        {/if}
      </ProfileHeader>
    </div>

    <div class="flex flex-col px-4 pb-6">
      {#if baseUser.isBot && baseUser.bot?.ownerUserId}
        {#key baseUser.bot?.ownerUserId}
          <BotOwnerRow ownerId={baseUser.bot?.ownerUserId} {onSendMessage} {onOpenProfile} />
        {/key}
      {/if}

      <!-- The same commands as the Profile Card, as plain menu entries. pb-0.5 adds
        to the section's own bottom space, so the last hover fill keeps 8px from
        the next divider. -->
      <div class="-mx-4" data-testid="profile-actions-section">
        <RoomGroupSection
          label={m('chat.profile.actions')}
          persistKey={serverStorageKey(serverScope.serverId, 'profile-actions-collapsed')}
          items={[]}
          separated
        >
          {#snippet content()}
            <div class="info-row-list gap-1 pb-0.5" data-testid="profile-commands">
              <UserCommands
                user={profileUser}
                canSendMessage={!!onSendMessage}
                onSendMessage={() => onSendMessage?.(userId)}
              />
            </div>
          {/snippet}
        </RoomGroupSection>
      </div>

      {#if bio}
        <div class="-mx-4" data-testid="profile-bio">
          <RoomGroupSection
            label={m('settings.profile.bio.label')}
            persistKey={serverStorageKey(serverScope.serverId, 'profile-bio-collapsed')}
            items={[]}
            testid="profile-bio-heading"
            separated
          >
            {#snippet content()}
              <div class="info-row-list">
                <InfoRow icon="icon-[uil--user]">
                  <UserBio {bio} timestampSettings={viewerTimeSettings} />
                </InfoRow>
              </div>
            {/snippet}
          </RoomGroupSection>
        </div>
      {/if}

      {#if hasDetails && !baseUser.deleted}
        <div class="-mx-4" data-testid="profile-details-section">
          <RoomGroupSection
            label={m('chat.profile.details')}
            persistKey={serverStorageKey(serverScope.serverId, 'profile-details-collapsed')}
            items={[]}
            separated
          >
            {#snippet content()}
              <div class="info-row-list">
                <ProfileDetails {userId} {timezone} {viewerSettings} />
              </div>
            {/snippet}
          </RoomGroupSection>
        </div>
      {/if}

      {#if baseUser.isBot}
        {#key baseUser.id}
          <BotPermissionSummary botId={baseUser.id} botOwnerId={baseUser.bot?.ownerUserId} />
        {/key}
      {/if}
    </div>
  {/if}
</div>
