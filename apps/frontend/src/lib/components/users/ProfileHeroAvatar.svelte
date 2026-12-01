<!--
@component

The avatar of the profile header: a full-width, rounded block filled with a
blurred, enlarged copy of the avatar, with the sharp, shadowed round avatar
centred on top and a presence badge in the lower corner. In the Profile View
(`view`) the avatar is 60% of the width, up to 16rem; in the Profile Card
(`card`) it is 6rem. The sharp avatar uses the large avatar URL; the blurred
copy uses the list-size URL, which browsers usually have cached already.
Without an avatar image, the block has a quiet fill around the placeholder.
-->
<script lang="ts">
  import type { ComponentProps } from 'svelte';
  import type { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
  import UserAvatar from '$lib/components/UserAvatar.svelte';
  import { getLiveAvatarUrl, getLiveAvatarUrlLarge } from '$lib/state/userProfiles.svelte';
  import { presenceDotColorClasses, presenceStatusLabel, showsPresence } from './presence';

  let {
    user,
    size,
    presence
  }: {
    user: ComponentProps<typeof UserAvatar>['user'] & { avatarUrlLarge?: string | null };
    /** `view` for the sidebar Profile View; `card` for the compact Profile Card. */
    size: 'view' | 'card';
    /** Current presence; absent hides the badge. */
    presence?: PresenceStatus;
  } = $props();

  const avatarUrl = $derived(
    user.deleted ? null : getLiveAvatarUrl(user.id, user.avatarUrl ?? null)
  );
  // Both sizes use the large URL: the list-size copy (96px) is soft for the
  // card's 6rem avatar on high-density displays.
  const sharpAvatarUrl = $derived(
    user.deleted
      ? null
      : getLiveAvatarUrlLarge(user.id, user.avatarUrlLarge || user.avatarUrl || null)
  );
  const badgePresence = $derived(
    // An unspecified presence (0) shows no badge.
    presence && !user.deleted && showsPresence(presence, user.isBot) ? presence : undefined
  );
  let failedUrl = $state<string | null>(null);
</script>

<div
  class={[
    'relative grid w-full place-items-center overflow-hidden rounded-lg bg-surface-emphasized/40',
    size === 'view' ? 'py-6' : 'py-4'
  ]}
  data-testid="profile-hero-avatar"
>
  {#if avatarUrl && failedUrl !== avatarUrl}
    <img
      src={avatarUrl}
      alt=""
      aria-hidden="true"
      class="absolute inset-0 h-full w-full scale-125 object-cover blur-xl saturate-150"
      onerror={() => (failedUrl = avatarUrl)}
    />
  {/if}
  <!-- A grid wrapper has no line box, so the shadow matches the circle. -->
  <div
    class={['relative grid rounded-full shadow-lg', size === 'view' ? 'w-3/5 max-w-64' : 'w-24']}
  >
    <!-- This component resolves the live URL, so the avatar uses it as given. -->
    <UserAvatar user={{ ...user, avatarUrl: sharpAvatarUrl }} size="hero" useLiveProfile={false} />
  </div>
  {#if badgePresence !== undefined}
    <!-- A media label like the play chip of previews: round, translucent, and
      light text, so it reads on any photo. 12px from both edges of the image. -->
    <span
      class="absolute end-3 bottom-3 flex items-center gap-1 rounded-full bg-black/55 px-2 py-0.5 text-xs font-medium text-white shadow-sm backdrop-blur-sm"
      data-testid="profile-presence"
    >
      <span
        class={['h-1.5 w-1.5 rounded-full', presenceDotColorClasses[badgePresence]]}
        aria-hidden="true"
      ></span>
      {presenceStatusLabel(badgePresence)}
    </span>
  {/if}
</div>
