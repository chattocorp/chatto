<script module lang="ts">
  import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import type { UserAvatarUserView } from '@chatto/client/timeline/users';
  import imageAvatar from '$lib/assets/chatto-icon-maskable.png';
  import AccountName from './users/AccountName.svelte';
  import UserAvatar from './UserAvatar.svelte';

  const { Story } = defineMeta({
    title: 'Components/UserAvatar',
    component: UserAvatar,
    tags: ['autodocs'],
    parameters: {
      docs: {
        description: {
          component:
            'Circular user avatars with optional presence and custom status. Bot identity appears beside the account name.'
        }
      }
    }
  });

  function user(
    id: string,
    displayName: string,
    presenceStatus: PresenceStatus
  ): UserAvatarUserView {
    return {
      id,
      login: id,
      displayName,
      deleted: false,
      avatarUrl: null,
      presenceStatus,
      customStatus: null
    };
  }

  const onlineUser = user('online', 'Online User', PresenceStatus.ONLINE);
  const awayUser = user('away', 'Away User', PresenceStatus.AWAY);
  const dndUser = user('dnd', 'DND User', PresenceStatus.DO_NOT_DISTURB);
  const offlineUser = user('offline', 'Offline User', PresenceStatus.OFFLINE);
  const fallbackNames = [
    'ChattoBot [DEV]',
    '[DEV] ChattoBot',
    '🕹️ Alice Smith',
    '王小明',
    'e\u0301mile',
    '👩‍💻',
    '🇺🇸',
    '!!!'
  ];
</script>

<script lang="ts">
  import { provideUserProfiles } from '$lib/state/userProfiles.svelte';

  provideUserProfiles();
</script>

<Story name="Presence dots" asChild>
  <div class="flex items-center gap-5 rounded-md bg-surface p-4">
    <UserAvatar user={onlineUser} size="md" showPresence />
    <UserAvatar user={awayUser} size="md" showPresence />
    <UserAvatar user={dndUser} size="md" showPresence />
    <UserAvatar user={offlineUser} size="md" showPresence />
  </div>
</Story>

<Story name="Current presence" asChild>
  <!-- The server store's current presence replaces the presence in the profile. -->
  <div class="flex items-center gap-5 rounded-md bg-surface p-4">
    <UserAvatar user={offlineUser} presence={PresenceStatus.ONLINE} size="md" showPresence />
    <UserAvatar user={offlineUser} presence={PresenceStatus.AWAY} size="md" showPresence />
    <UserAvatar
      user={offlineUser}
      presence={PresenceStatus.DO_NOT_DISTURB}
      size="md"
      showPresence
    />
    <UserAvatar user={offlineUser} presence={PresenceStatus.OFFLINE} size="md" showPresence />
  </div>
</Story>

<Story name="Plain avatars" asChild>
  <div class="flex items-center gap-4 rounded-md bg-surface p-4">
    <UserAvatar user={onlineUser} size="xs" />
    <UserAvatar user={awayUser} size="sm" />
    <UserAvatar user={dndUser} size="md" />
  </div>
</Story>

<Story name="Unicode fallback avatars" asChild>
  <div class="flex flex-wrap gap-6 rounded-md bg-surface p-6">
    {#each fallbackNames as name, index (name)}
      <div class="flex flex-col items-center gap-3">
        <UserAvatar
          user={user('fallback-' + index, name, PresenceStatus.OFFLINE)}
          size="xl"
          useLiveProfile={false}
        />
        <bdi>{name}</bdi>
      </div>
    {/each}
  </div>
</Story>

<Story name="Emoji fallback sizes" asChild>
  <div class="flex items-center gap-5 rounded-md bg-surface p-6">
    {#each ['xs', 'sm', 'md', 'message', 'lg', 'xl', '2xl'] as const as size (size)}
      <UserAvatar
        user={user('emoji-sizes', '👩‍💻', PresenceStatus.OFFLINE)}
        {size}
        useLiveProfile={false}
      />
    {/each}
  </div>
</Story>

<Story name="Hero" asChild>
  <div class="flex w-72 flex-col gap-4 rounded-md bg-surface p-4">
    <UserAvatar
      user={user('hero-fallback', 'Maya Okafor', PresenceStatus.ONLINE)}
      size="hero"
      useLiveProfile={false}
    />
  </div>
</Story>

<Story name="Bot accounts" asChild>
  <div class="flex flex-wrap items-center gap-6 rounded-md bg-surface p-6">
    {#each ['xs', 'sm', 'md', 'message', 'lg', 'xl', '2xl'] as const as size (size)}
      <div class="flex flex-col items-center gap-3">
        <UserAvatar user={{ ...onlineUser, displayName: 'Assistant', isBot: true }} {size} />
        <AccountName name="Assistant" identity={{ isBot: true }} />
        <span class="text-xs text-muted">{size}</span>
      </div>
    {/each}
  </div>
</Story>

<Story name="Bots with status" asChild>
  <div class="flex items-center gap-6 rounded-md bg-surface p-6">
    <UserAvatar
      user={{ ...onlineUser, displayName: 'Assistant', isBot: true }}
      size="sm"
      showPresence
    />
    <UserAvatar
      user={{
        ...onlineUser,
        displayName: 'Assistant',
        isBot: true,
        customStatus: { emoji: '🔧', text: 'Building', expiresAt: null }
      }}
      size="message"
      showPresence
      showStatus
    />
    <UserAvatar user={onlineUser} size="message" showPresence />
  </div>
</Story>

<Story name="Bot avatar images" asChild>
  <div class="flex max-w-2xl items-center justify-center gap-16 rounded-xl bg-surface px-10 py-12">
    <div class="flex flex-col items-center gap-6">
      <div class="flex items-center gap-6">
        <UserAvatar user={{ ...onlineUser, displayName: 'Assistant', isBot: true }} size="sm" />
        <UserAvatar
          user={{ ...onlineUser, displayName: 'Assistant', isBot: true }}
          size="message"
          showPresence
        />
        <UserAvatar user={{ ...onlineUser, displayName: 'Assistant', isBot: true }} size="xl" />
      </div>
      <div class="flex items-center gap-6">
        {#each ['xs', 'sm', 'message'] as const as size (size)}
          <UserAvatar
            user={{ ...onlineUser, displayName: 'Assistant', isBot: true, avatarUrl: imageAvatar }}
            {size}
          />
        {/each}
      </div>
      <span class="text-sm text-muted">Actual avatar sizes</span>
    </div>
  </div>
</Story>
