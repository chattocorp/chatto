<!--
@component

The avatar of the profile header: a full-width block filled with a blurred,
enlarged copy of the avatar, with the sharp, shadowed round avatar centred on
top. In the Profile View (`view`) the avatar is 60% of the width, up to 16rem;
in the Profile Card (`card`) it is 6rem. The sharp avatar uses the large
avatar URL; the blurred copy uses the list-size URL, which browsers usually
have cached already. The block uses the Inset Frame, as the server banner in
the sidebar does. Without an avatar image, the block shows the inset fill
around the placeholder.
-->
<script lang="ts">
  import type { ComponentProps } from 'svelte';
  import UserAvatar from '$lib/components/UserAvatar.svelte';
  import { getLiveAvatarUrl, getLiveAvatarUrlLarge } from '$lib/state/userProfiles.svelte';

  let {
    user,
    size = 'view'
  }: {
    user: ComponentProps<typeof UserAvatar>['user'] & { avatarUrlLarge?: string | null };
    /** `view` for the sidebar Profile View; `card` for the compact Profile Card. */
    size?: 'view' | 'card';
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

<!-- The same Inset Frame as the server banner in the sidebar. -->
<div class="inset-frame" data-testid="profile-hero-avatar">
  <div
    class={[
      'relative grid w-full place-items-center overflow-hidden inset-content',
      size === 'view' ? 'py-6' : 'py-4'
    ]}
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
      <UserAvatar
        user={{ ...user, avatarUrl: largeAvatarUrl }}
        size="hero"
        useLiveProfile={false}
      />
    </div>
  </div>
</div>
