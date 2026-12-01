<!--
@component

Shared header of the Profile Card and the Profile View, centred: the avatar on
a blurred backdrop (ProfileHeroAvatar), the name, the login with the
presence, the custom status, and the assigned roles. `size` selects the
compact card or the larger view. `avatarMenu` can make the avatar a menu
button. Callers supply live values. `children` renders after the roles, for
example verified identities; `actions` renders last, centred.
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
    avatarMenu,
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
    /** `card` for popovers and sheets; `view` for the larger sidebar header. */
    size?: 'card' | 'view';
    /** Render the name as the page's `h2`. */
    heading?: boolean;
    /**
     * Makes the avatar a button that opens the user's menu, so keyboard users
     * can reach it without a right-click.
     */
    avatarMenu?: {
      label: string;
      expanded: boolean;
      onclick: (event: MouseEvent) => void;
    };
    actions?: Snippet;
    children?: Snippet;
    class?: string;
  } = $props();

  const view = $derived(size === 'view');
</script>

<!-- The avatar frame keeps the server banner's 8px inset; the text keeps the
  usual 16px gutter. -->
<div class={['min-w-0 pt-2 pb-4 text-center', className]} data-testid="profile-header">
  <div class="px-2">
    {#if avatarMenu}
      <button
        type="button"
        class="block w-full cursor-pointer rounded-lg focus-visible:ring-2 focus-visible:ring-action/35 focus-visible:outline-none"
        aria-haspopup="dialog"
        aria-expanded={avatarMenu.expanded}
        data-testid="profile-user-menu-button"
        onclick={avatarMenu.onclick}
      >
        <!-- Hidden text names the button. The avatar is decorative, so its initials
          do not become part of the name. -->
        <span class="sr-only">{avatarMenu.label}</span>
        <span class="block" aria-hidden="true"><ProfileHeroAvatar {user} {size} /></span>
      </button>
    {:else}
      <ProfileHeroAvatar {user} {size} />
    {/if}
  </div>
  <div class="mt-3 min-w-0 px-4">
    <svelte:element this={heading ? 'h2' : 'div'} class="min-w-0" data-testid="profile-name">
      <AccountName
        {name}
        identity={user}
        class={['font-semibold', view ? 'text-2xl' : 'text-lg']}
      />
    </svelte:element>
    <!-- Presence is named on the login line instead of a dot on the avatar. -->
    <div class="flex min-w-0 flex-wrap items-center justify-center gap-x-2 leading-snug text-muted">
      <span class="truncate" dir="auto">@{login}</span>
      {#if presence !== undefined && !user.deleted}
        <span aria-hidden="true">·</span>
        <span class="flex items-center gap-1.5" data-testid="profile-presence">
          <span
            class={['h-2 w-2 rounded-full', presenceDotColorClasses[presence]]}
            aria-hidden="true"
          ></span>
          {presenceStatusLabel(presence)}
        </span>
      {/if}
    </div>
  </div>
  <div class="px-4">
    <UserCustomStatusBadge status={customStatus} showText textSize="base" class="mt-1 max-w-full" />
  </div>
  {#if !user.deleted}
    <ProfileRoles userId={user.id} class="mt-3 justify-center px-4" />
  {/if}
  {#if children}
    <div class="mt-3 min-w-0 px-4">{@render children()}</div>
  {/if}
  {#if actions}
    <div class="mt-4 flex flex-wrap justify-center gap-2 px-4">
      {@render actions()}
    </div>
  {/if}
</div>
