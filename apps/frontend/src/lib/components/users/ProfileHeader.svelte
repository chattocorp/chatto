<!--
@component

Shared header of the Profile Card and the Profile View: the avatar with
presence, the name, login, custom status, and assigned roles. Callers supply
live values; `actions` renders at the end of the avatar row, for example the
quick actions and the Profile View's menu button. `children` renders after the
roles, for example verified identities.
-->
<script lang="ts">
  import type { ComponentProps, Snippet } from 'svelte';
  import type { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
  import type { CustomUserStatus } from '@chatto/client/api/userSummary';
  import UserAvatar from '$lib/components/UserAvatar.svelte';
  import UserCustomStatusBadge from '$lib/components/UserCustomStatusBadge.svelte';
  import AccountName from './AccountName.svelte';
  import ProfileRoles from './ProfileRoles.svelte';

  let {
    user,
    name,
    login,
    presence,
    customStatus,
    size = 'card',
    heading = false,
    actions,
    children,
    class: className
  }: {
    user: ComponentProps<typeof UserAvatar>['user'] &
      ComponentProps<typeof AccountName>['identity'];
    /** Live display name, with the login as fallback. */
    name: string;
    /** Live login, shown with an `@` prefix. */
    login: string;
    presence?: PresenceStatus;
    customStatus?: CustomUserStatus | null;
    /** `card` for popovers and sheets; `view` for the taller sidebar header. */
    size?: 'card' | 'view';
    /** Render the name as the page's `h2`. */
    heading?: boolean;
    actions?: Snippet;
    children?: Snippet;
    class?: string;
  } = $props();

  const view = $derived(size === 'view');
</script>

<div class={['min-w-0 px-4 pt-4 pb-4 text-start', className]} data-testid="profile-header">
  <div class="flex items-end justify-between gap-2">
    <UserAvatar
      {user}
      {presence}
      size={view ? '2xl' : 'xl'}
      showPresence={presence !== undefined}
    />
    {#if actions}
      <div class="flex items-center gap-1">{@render actions()}</div>
    {/if}
  </div>
  <div class="mt-3 min-w-0">
    <svelte:element this={heading ? 'h2' : 'div'} class="min-w-0" data-testid="profile-name">
      <AccountName
        {name}
        identity={user}
        class={['font-semibold', view ? 'text-2xl' : 'text-base']}
      />
    </svelte:element>
    <!-- Reviewed exception to one text size per popover: the card's login and
         roles are one step smaller than its commands, so the name leads. -->
    <div class={['truncate leading-snug text-muted', !view && 'text-xs']} dir="auto">
      @{login}
    </div>
  </div>
  <UserCustomStatusBadge status={customStatus} showText class="mt-1 max-w-full text-muted" />
  {#if !user.deleted}
    <ProfileRoles userId={user.id} class={['mt-3', !view && 'text-xs']} />
  {/if}
  {#if children}
    <div class="mt-3 min-w-0">{@render children()}</div>
  {/if}
</div>
