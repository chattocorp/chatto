<!-- @component
Wraps a user name or avatar in a room system event. When `onOpenUser` is set,
a click anchors the user menu and a right-click opens it at the pointer. Without `onOpenUser`, the content renders unchanged.
-->
<script lang="ts">
  import type { OpenMessageUser } from '../messages/messageUserInteractions.svelte';
  import { userMenuTrigger } from '$lib/components/users/UserMenuState.svelte';
  import type { Snippet } from 'svelte';
  import type { ClassValue } from 'svelte/elements';
  import type { UserAvatarUserView } from '@chatto/client/timeline/users';

  let {
    user,
    onOpenUser,
    onfocus,
    onblur,
    class: className,
    children
  }: {
    user: UserAvatarUserView;
    onOpenUser?: OpenMessageUser;
    onfocus?: () => void;
    onblur?: (event: FocusEvent) => void;
    class?: ClassValue;
    children: Snippet;
  } = $props();

  const trigger = userMenuTrigger((placement) => onOpenUser?.(user, placement));
</script>

{#if onOpenUser}
  <button
    type="button"
    class={['cursor-pointer', className]}
    {onfocus}
    {onblur}
    onclick={(event) => onOpenUser?.(user, event.currentTarget)}
    {@attach trigger}
  >
    {@render children()}
  </button>
{:else}
  {@render children()}
{/if}
