<!--
@component

The Profile View's avatar: a centred circle up to 20rem wide that shows a
blurred, enlarged copy of the avatar, with the sharp, shadowed avatar at 82% of its
width in the middle. The sharp avatar uses the large avatar URL; the blurred
copy uses the list-size URL, which browsers usually have cached already.
Without an avatar image, the circle has a quiet fill around the placeholder.
-->
<script lang="ts">
  import type { ComponentProps } from 'svelte';
  import UserAvatar from '$lib/components/UserAvatar.svelte';
  import { getLiveAvatarUrl, getLiveAvatarUrlLarge } from '$lib/state/userProfiles.svelte';

  let {
    user
  }: {
    user: ComponentProps<typeof UserAvatar>['user'] & { avatarUrlLarge?: string | null };
  } = $props();

  const avatarUrl = $derived(
    user.deleted ? null : getLiveAvatarUrl(user.id, user.avatarUrl ?? null)
  );
  const largeAvatarUrl = $derived(
    user.deleted
      ? null
      : getLiveAvatarUrlLarge(user.id, user.avatarUrlLarge || user.avatarUrl || null)
  );
  let failedUrl = $state<string | null>(null);
</script>

<div
  class="relative mx-auto grid aspect-square w-full max-w-80 place-items-center overflow-hidden rounded-full bg-surface-emphasized/40"
  data-testid="profile-hero-avatar"
>
  {#if avatarUrl && failedUrl !== avatarUrl}
    <img
      src={avatarUrl}
      alt=""
      aria-hidden="true"
      class="absolute inset-0 h-full w-full scale-110 object-cover blur-lg saturate-150"
      onerror={() => (failedUrl = avatarUrl)}
    />
  {/if}
  <div class="relative w-[82%] rounded-full shadow-lg">
    <!-- This component resolves the live URL, so the avatar uses it as given. -->
    <UserAvatar user={{ ...user, avatarUrl: largeAvatarUrl }} size="hero" useLiveProfile={false} />
  </div>
</div>
