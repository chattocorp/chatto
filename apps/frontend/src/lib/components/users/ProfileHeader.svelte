<!--
@component

Shared header of the Profile Card and the Profile View: the avatar on a
blurred backdrop (ProfileHeroAvatar) with a presence badge in its lower
corner, then the name and login, then one information row each for the custom
status and the assigned roles. `size` selects the compact card or the larger
view. `avatarMenu` can make the avatar a menu button. Callers supply live
values. `children` renders after the rows, for example verified identities;
`actions` renders last.
-->
<script lang="ts">
  import type { ComponentProps, Snippet } from 'svelte';
  import type { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
  import type { CustomUserStatus } from '@chatto/client/api/userSummary';
  import UserAvatar from '$lib/components/UserAvatar.svelte';
  import { presenceDotColorClasses, presenceStatusLabel, showsPresence } from './presence';
  import AccountName from './AccountName.svelte';
  import ProfileHeroAvatar from './ProfileHeroAvatar.svelte';
  import ProfileRoles from './ProfileRoles.svelte';
  import ProfileStatusRow from './ProfileStatusRow.svelte';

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
  // Text starts where the icons of the rows below start: a menu entry's icon
  // in the card (8px), a sidebar section row's icon in the view (12px). Rows
  // widen their padding in comfortable density, and the text follows.
  const textInset = $derived(
    view ? 'px-3 comfortable-density:px-5' : 'px-2 comfortable-density:px-4'
  );
  const showPresence = $derived(
    presence !== undefined && !user.deleted && showsPresence(presence, user.isBot)
  );
</script>

<!-- The avatar frame keeps the server banner's 8px inset; the text keeps the
  usual 16px gutter. -->
<div class={['min-w-0 pt-2 pb-2', className]} data-testid="profile-header">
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
        screen readers announce it. It sits 12px inside the image on both
        edges: end-5 minus the 8px gutter, and bottom-3. -->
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
  <div class={['mt-2 min-w-0 text-start', textInset]}>
    <svelte:element this={heading ? 'h2' : 'div'} class="min-w-0" data-testid="profile-name">
      <AccountName
        {name}
        identity={user}
        class={['leading-tight font-semibold', view ? 'text-2xl' : 'text-lg']}
      />
    </svelte:element>
    <div class="truncate leading-snug text-muted" dir="auto">@{login}</div>
  </div>
  <!-- One fact per row, each with a leading icon, so long values wrap cleanly.
    The rows use the menu entry layout, so their icons align with the menu
    entries below the card and the section rows below the view. -->
  <!-- -mb-1 cancels the last row's bottom padding, so the header ends 8px below
    its last text, as a menu section does. -->
  <div class={['mt-1 -mb-1 empty:hidden', view ? 'px-2' : 'px-1']}>
    <ProfileStatusRow status={customStatus} />
    {#if !user.deleted}
      <ProfileRoles userId={user.id} />
    {/if}
  </div>
  {#if children}
    <div class={['mt-2 min-w-0', textInset]}>{@render children()}</div>
  {/if}
  {#if actions}
    <div class={['mt-3 flex flex-wrap gap-2', textInset]}>
      {@render actions()}
    </div>
  {/if}
</div>
