<!--
@component

Shared header of the Profile Card and the Profile View, centred: the avatar on
a blurred backdrop (ProfileHeroAvatar) with a presence badge in its lower
corner, then two rows: the name with the assigned roles, and the login with
the custom status. `size` selects the compact card or the larger view.
`avatarMenu` can make the avatar a menu button. Callers supply live values.
`children` renders after the rows, for example verified identities; `actions`
renders last, centred.
-->
<script lang="ts">
  import type { ComponentProps, Snippet } from 'svelte';
  import type { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
  import type { CustomUserStatus } from '@chatto/client/api/userSummary';
  import UserAvatar from '$lib/components/UserAvatar.svelte';
  import UserCustomStatusBadge from '$lib/components/UserCustomStatusBadge.svelte';
  import { presenceDotColorClasses, presenceStatusLabel, showsPresence } from './presence';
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
  const showPresence = $derived(
    presence !== undefined && !user.deleted && showsPresence(presence, user.isBot)
  );
</script>

<!-- The avatar frame keeps the server banner's 8px inset; the text keeps the
  usual 16px gutter. -->
<div class={['min-w-0 pt-2 pb-3 text-center', className]} data-testid="profile-header">
  <div class="relative px-2">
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
    {#if showPresence && presence !== undefined}
      <!-- A media label like the play chip of previews: round, translucent, and
        light text, so it reads on any photo. Outside the avatar button, so
        screen readers announce it. It sits 7px inside the image on both edges:
        8px gutter, 1px border, and 4px rim before the image. -->
      <span
        class="absolute end-5 bottom-3 flex items-center gap-1 rounded-full bg-black/55 px-2 py-0.5 text-xs font-medium text-white shadow-sm backdrop-blur-sm"
        data-testid="profile-presence"
      >
        <span
          class={['h-1.5 w-1.5 rounded-full', presenceDotColorClasses[presence]]}
          aria-hidden="true"
        ></span>
        {presenceStatusLabel(presence)}
      </span>
    {/if}
  </div>
  <!-- Two rows: the name with its roles, then the login with the custom status. -->
  <div class="mt-2 flex min-w-0 flex-wrap items-center justify-center gap-x-2 gap-y-1 px-4">
    <svelte:element this={heading ? 'h2' : 'div'} class="min-w-0" data-testid="profile-name">
      <AccountName
        {name}
        identity={user}
        class={['leading-tight font-semibold', view ? 'text-2xl' : 'text-lg']}
      />
    </svelte:element>
    {#if !user.deleted}
      <ProfileRoles userId={user.id} class="justify-center" />
    {/if}
  </div>
  <div
    class="mt-0.5 flex min-w-0 flex-wrap items-center justify-center gap-x-3 px-4 leading-snug text-muted"
  >
    <span class="truncate" dir="auto">@{login}</span>
    <!-- The badge hides itself when the status expires. -->
    <UserCustomStatusBadge status={customStatus} showText textSize="base" class="max-w-full" />
  </div>
  {#if children}
    <div class="mt-2 min-w-0 px-4">{@render children()}</div>
  {/if}
  {#if actions}
    <div class="mt-3 flex flex-wrap justify-center gap-2 px-4">
      {@render actions()}
    </div>
  {/if}
</div>
