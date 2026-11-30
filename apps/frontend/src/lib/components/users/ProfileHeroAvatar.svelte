<!--
@component

The Profile View's avatar: a centred circle up to 16rem wide that shows a
blurred, enlarged copy of the avatar, with the sharp avatar at 60% of its
width in the middle. It uses the avatar URL that the server sends, which is
usually a 96 px variant. Without an avatar image, the circle has a quiet fill
around the placeholder.
-->
<script lang="ts">
  import type { ComponentProps } from 'svelte';
  import UserAvatar from '$lib/components/UserAvatar.svelte';
  import { getLiveAvatarUrl } from '$lib/state/userProfiles.svelte';

  let {
    user
  }: {
    user: ComponentProps<typeof UserAvatar>['user'];
  } = $props();

  const avatarUrl = $derived(
    user.deleted ? null : getLiveAvatarUrl(user.id, user.avatarUrl ?? null)
  );
  let failedUrl = $state<string | null>(null);
</script>

<div
  class="relative mx-auto grid aspect-square w-full max-w-64 place-items-center overflow-hidden rounded-full bg-surface-emphasized/40"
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
  <div class="relative w-3/5">
    <UserAvatar {user} size="hero" />
  </div>
</div>
