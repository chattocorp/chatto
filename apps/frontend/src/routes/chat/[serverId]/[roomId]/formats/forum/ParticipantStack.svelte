<!--
@component
Overlapping avatars of the participants of a topic. The stack is decorative;
the owner gives the participants an accessible text when it needs one.
-->
<script lang="ts">
  import type { UserAvatarUserView } from '@chatto/client/timeline/users';
  import UserAvatar from '$lib/components/UserAvatar.svelte';

  let { users }: { users: UserAvatarUserView[] } = $props();
</script>

<span class="flex items-center" aria-hidden="true">
  {#each users as user, index (user.id)}
    <UserAvatar
      {user}
      size="compact"
      class={index > 0 ? '-ms-2 ring-2 ring-background' : 'ring-2 ring-background'}
    />
  {/each}
</span>
