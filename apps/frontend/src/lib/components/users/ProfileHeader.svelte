<!--
@component

Shared header of the Profile Card and the Profile View: the avatar, the name,
login, presence, custom status, and assigned roles. The card is left-aligned
and shows presence as a dot on the avatar. The view is centred: it shows the
avatar on a blurred backdrop (ProfileHeroAvatar), which `avatarMenu` can make
a menu button, and names the presence beside the login. Callers supply live
values. `children` renders after the roles, for example verified identities;
`actions` renders last, centred.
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
    /** `card` for popovers and sheets; `view` for the taller sidebar header. */
    size?: 'card' | 'view';
    /** Render the name as the page's `h2`. */
    heading?: boolean;
    /**
     * Makes the view's avatar a button that opens the user's menu, so keyboard
     * users can reach it without a right-click.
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

<div
  class={['min-w-0 px-4 pt-4 pb-4', view ? 'text-center' : 'text-start', className]}
  data-testid="profile-header"
>
  {#if view && avatarMenu}
    <button
      type="button"
      class="block w-full cursor-pointer rounded-xl focus-visible:ring-2 focus-visible:ring-action/35 focus-visible:outline-none"
      aria-haspopup="dialog"
      aria-expanded={avatarMenu.expanded}
      data-testid="profile-user-menu-button"
      onclick={avatarMenu.onclick}
    >
      <!-- Hidden text names the button. The avatar is decorative, so its initials
        do not become part of the name. -->
      <span class="sr-only">{avatarMenu.label}</span>
      <span class="block" aria-hidden="true"><ProfileHeroAvatar {user} /></span>
    </button>
  {:else if view}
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
    {#if view && presence !== undefined && !user.deleted}
      <!-- The view names the presence on the login line instead of an avatar dot. -->
      <div
        class="flex min-w-0 flex-wrap items-center justify-center gap-x-2 leading-snug text-muted"
      >
        <span class="truncate" dir="auto">@{login}</span>
        <span aria-hidden="true">·</span>
        <span class="flex items-center gap-1.5" data-testid="profile-presence">
          <span
            class={['h-2 w-2 rounded-full', presenceDotColorClasses[presence]]}
            aria-hidden="true"
          ></span>
          {presenceStatusLabel(presence)}
        </span>
      </div>
    {:else}
      <div class="truncate leading-snug text-muted" dir="auto">@{login}</div>
    {/if}
  </div>
  <UserCustomStatusBadge
    status={customStatus}
    showText
    textSize={view ? 'base' : 'small'}
    class="mt-1 max-w-full"
  />
  {#if !user.deleted}
    <ProfileRoles userId={user.id} class={view ? 'mt-3 justify-center' : 'mt-3'} />
  {/if}
  {#if children}
    <div class="mt-3 min-w-0">{@render children()}</div>
  {/if}
  {#if actions}
    <div class="mt-4 flex flex-wrap justify-center gap-2">
      {@render actions()}
    </div>
  {/if}
</div>
