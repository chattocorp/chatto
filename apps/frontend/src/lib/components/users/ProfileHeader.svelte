<!--
@component

Shared header of the Profile Card and the Profile View: the avatar on a
blurred backdrop (ProfileHeroAvatar) with a presence badge in its lower
corner, then the name and login, then one information row each for the custom
status and the assigned roles. `size` selects the compact card or the larger
view. Callers supply live values. `children` renders last, for example
verified identities.
-->
<script lang="ts">
  import type { ComponentProps, Snippet } from 'svelte';
  import type { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
  import type { CustomUserStatus } from '@chatto/client/api/userSummary';
  import UserAvatar from '$lib/components/UserAvatar.svelte';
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
</script>

<!-- The avatar block keeps the server banner's 8px inset; the text follows the
  rows below it (see textInset). -->
<div class={['min-w-0 pt-2 pb-2', className]} data-testid="profile-header">
  <div class="px-2">
    <ProfileHeroAvatar {user} {size} {presence} />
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
  <!-- One fact per row (InfoRow), so long values wrap cleanly. -mb-1 cancels
    the last row's bottom padding: the header ends 8px below its last text,
    whether or not there are rows, as a menu section does. -->
  <div class={['-mb-1 info-row-list empty:hidden', view ? 'px-2' : 'px-1']}>
    <ProfileStatusRow status={customStatus} />
    {#if !user.deleted}
      <!-- The roles query can read its key while the parent removes a deleted
        profile. An empty ID disables the query during that update. -->
      <ProfileRoles userId={user?.id ?? ''} />
    {/if}
  </div>
  {#if children}
    <!-- Hidden when the snippet renders nothing, such as no verified identities. -->
    <div class={['mt-2 min-w-0 empty:hidden', textInset]}>{@render children()}</div>
  {/if}
</div>
