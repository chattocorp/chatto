<!--
@component

Shared header of the Profile Card and the Profile View: the avatar, the name,
login, presence, custom status, and assigned roles. The card shows presence as
a dot on the avatar. The view shows the avatar on a blurred backdrop
(ProfileHeroAvatar) and names the presence in text before the custom status.
Callers supply live values. `children` renders after the roles, for example
verified identities; `actions` renders last, as a grid of equal-width actions.
-->
<script lang="ts">
  import type { ComponentProps, Snippet } from 'svelte';
  import type { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
  import type { CustomUserStatus } from '@chatto/client/api/userSummary';
  import UserAvatar from '$lib/components/UserAvatar.svelte';
  import UserCustomStatusBadge from '$lib/components/UserCustomStatusBadge.svelte';
  import { presenceDotColorClasses, presenceStatusLabel } from './presence';
  import AccountName from './AccountName.svelte';
  import ProfileHeroAvatar from './ProfileHeroAvatar.svelte';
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
      ComponentProps<typeof AccountName>['identity'] &
      ComponentProps<typeof ProfileHeroAvatar>['user'];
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
  {#if view}
    <ProfileHeroAvatar {user} />
  {:else}
    <UserAvatar {user} {presence} size="xl" showPresence={presence !== undefined} />
  {/if}
  <div class="mt-3 min-w-0">
    <svelte:element this={heading ? 'h2' : 'div'} class="min-w-0" data-testid="profile-name">
      <AccountName
        {name}
        identity={user}
        class={['font-semibold', view ? 'text-2xl' : 'text-base']}
      />
    </svelte:element>
    <div class="truncate leading-snug text-muted" dir="auto">@{login}</div>
  </div>
  {#if view && presence !== undefined && !user.deleted}
    <div class="mt-2 flex min-w-0 flex-wrap items-center gap-x-2 text-muted">
      <span class="flex items-center gap-1.5" data-testid="profile-presence">
        <span class={['h-2 w-2 rounded-full', presenceDotColorClasses[presence]]} aria-hidden="true"
        ></span>
        {presenceStatusLabel(presence)}
      </span>
      {#if customStatus}
        <span aria-hidden="true">·</span>
        <UserCustomStatusBadge status={customStatus} showText class="max-w-full min-w-0" />
      {/if}
    </div>
  {:else}
    <UserCustomStatusBadge status={customStatus} showText class="mt-1 max-w-full text-muted" />
  {/if}
  {#if !user.deleted}
    <ProfileRoles userId={user.id} class="mt-3" />
  {/if}
  {#if children}
    <div class="mt-3 min-w-0">{@render children()}</div>
  {/if}
  {#if actions}
    <div class="mt-4 grid grid-cols-[repeat(auto-fit,minmax(6rem,1fr))] gap-2">
      {@render actions()}
    </div>
  {/if}
</div>
