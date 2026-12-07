<!--
@component

Shared presentation for one message. Timeline and search surfaces provide
their own contextual metadata and actions while this component keeps message
identity, body rendering, and row geometry consistent.
-->
<script lang="ts">
  import { experimentalFeatures } from '$lib/state/experimentalFeatures.svelte';
  import ExperimentalMessageHeader from './ExperimentalMessageHeader.svelte';
  import AccountName from '$lib/components/users/AccountName.svelte';
  import UserCustomStatusBadge from '$lib/components/UserCustomStatusBadge.svelte';
  import { getLiveCustomStatus } from '$lib/state/userProfiles.svelte';
  import type { Snippet } from 'svelte';
  import type { ClassValue } from 'svelte/elements';
  import type { UserAvatarUserView } from '@chatto/client/timeline/users';
  import type { RoomMember } from '$lib/state/room';
  import type { RoomMembersStore } from '@chatto/client/room/members';
  import type { TimeFormatSettings } from '$lib/utils/formatTime';
  import UserAvatar from '$lib/components/UserAvatar.svelte';
  import DeletedUserLabel from '$lib/components/DeletedUserLabel.svelte';
  import { LoadingDots } from '$lib/ui';
  import MessageContent from '$lib/components/MessageContent.svelte';
  import { m } from '$lib/i18n/messages';

  let {
    eventId,
    artifactOwner,
    actor,
    displayName,
    missingActorIsDeleted = true,
    authorLoading = false,
    body = null,
    deleted = false,
    edited = false,
    echoedToChannel = false,
    viewerLogin,
    compact = false,
    avatarOffset = false,
    hasFooter = false,
    class: className,
    rowClass,
    members = [],
    mentionStore,
    roleHandles = [],
    timestampSettings,
    timestampLocale,
    onMentionClick,
    onActorClick,
    onActorContextMenu,
    onActorTouchStart,
    ontouchstart,
    ontouchend,
    ontouchmove,
    ontouchcancel,
    oncontextmenu,
    onmousedown,
    onmouseup,
    onmouseleave,
    bodyElement = $bindable(),
    compactLeading,
    prelude,
    authorSuffix,
    headerMeta,
    timelineClock = false,
    afterBody,
    actions,
    post = false,
    heading,
    authorBadge,
    postFooter
  }: {
    eventId: string;
    /** Loaded message identity that owns reusable images and diagram layouts. */
    artifactOwner?: object;
    actor: UserAvatarUserView | null;
    displayName: string;
    missingActorIsDeleted?: boolean;
    /** Keep the author name empty while a realtime lookup is pending. */
    authorLoading?: boolean;
    body?: string | null;
    deleted?: boolean;
    edited?: boolean;
    echoedToChannel?: boolean;
    viewerLogin?: string;
    compact?: boolean;
    avatarOffset?: boolean;
    hasFooter?: boolean;
    class?: ClassValue;
    rowClass?: ClassValue;
    members?: RoomMember[];
    /** Shared lookup owner for user mentions in this message. */
    mentionStore?: RoomMembersStore;
    roleHandles?: string[];
    timestampSettings?: TimeFormatSettings;
    timestampLocale?: string;
    onMentionClick?: (userId: string, anchorRect: DOMRect) => void;
    onActorClick?: (event: MouseEvent) => void;
    onActorContextMenu?: (event: MouseEvent) => void;
    onActorTouchStart?: (event: TouchEvent) => void;
    ontouchstart?: (event: TouchEvent) => void;
    ontouchend?: (event: TouchEvent) => void;
    ontouchmove?: (event: TouchEvent) => void;
    ontouchcancel?: (event: TouchEvent) => void;
    oncontextmenu?: (event: MouseEvent) => void;
    onmousedown?: (event: MouseEvent) => void;
    onmouseup?: (event: MouseEvent) => void;
    onmouseleave?: (event: MouseEvent) => void;
    bodyElement?: HTMLElement;
    compactLeading?: Snippet;
    prelude?: Snippet;
    authorSuffix?: Snippet;
    headerMeta?: Snippet;
    /** Keep the timeline clock visible and subdued in the experimental header. */
    timelineClock?: boolean;
    afterBody?: Snippet;
    actions?: Snippet;
    /**
     * Show the message as a flat forum post: the avatar in a gutter, a header
     * row (author, badge, and header metadata), the body below in line with
     * the author, and a divider after the post. Forum topic pages use it.
     * `compact` does not apply.
     */
    post?: boolean;
    /** Post only: content above the post, such as a topic title. */
    heading?: Snippet;
    /** Post only: a badge after the author name, such as the author's role. */
    authorBadge?: Snippet;
    /** Post only: content after the body, such as the post's action row. */
    postFooter?: Snippet;
  } = $props();

  const actorInteractive = $derived(
    actor !== null && (!!onActorClick || !!onActorContextMenu || !!onActorTouchStart)
  );
  // Read the current profile so retained messages follow status changes and clears.
  const customStatus = $derived(
    actor && !actor.deleted && !authorLoading && !compact
      ? getLiveCustomStatus(actor.id, actor.customStatus)
      : null
  );
</script>

{#snippet actorAvatar(positionClass: ClassValue, size: 'message' | 'md')}
  {#if actor && !actor.deleted}
    {#if actorInteractive}
      <button
        type="button"
        class={[positionClass, 'cursor-pointer']}
        onclick={onActorClick}
        ontouchstart={onActorTouchStart}
        oncontextmenu={onActorContextMenu}
      >
        <UserAvatar user={actor} {size} class="shadow-md" />
      </button>
    {:else}
      <div class={positionClass}>
        <UserAvatar user={actor} {size} class="shadow-md" />
      </div>
    {/if}
  {:else}
    {@const deletedActor = actor?.deleted || (missingActorIsDeleted && !authorLoading)}
    <div
      class={[
        positionClass,
        'flex items-center justify-center rounded-full bg-surface-emphasized text-muted shadow-md ring-1 ring-surface-emphasized/30',
        size === 'message' ? 'h-11 w-11' : 'h-10 w-10'
      ]}
      role="img"
      aria-label={deletedActor ? m('common.deleted_user') : displayName}
    >
      <span
        class={['iconify text-xl', deletedActor ? 'icon-[uil--user-times]' : 'icon-[uil--user]']}
        aria-hidden="true"
      ></span>
    </div>
  {/if}
{/snippet}

{#snippet author(identity: Snippet<[UserAvatarUserView]>, fallbackClass: string)}
  {#if actor && !actor.deleted}
    {#snippet authorLabel()}
      {@render identity(actor)}
      <UserCustomStatusBadge status={customStatus} />
      {@render authorSuffix?.()}
      {@render authorBadge?.()}
    {/snippet}
    {#if actorInteractive}
      <button
        type="button"
        class="inline-flex max-w-full min-w-0 cursor-pointer items-center gap-1.5 leading-tight font-semibold"
        onclick={onActorClick}
        ontouchstart={onActorTouchStart}
        oncontextmenu={onActorContextMenu}
      >
        {@render authorLabel()}
      </button>
    {:else}
      <strong
        class="inline-flex max-w-full min-w-0 items-center gap-1.5 leading-tight font-semibold"
      >
        {@render authorLabel()}
      </strong>
    {/if}
  {:else if authorLoading && !actor?.deleted}
    <LoadingDots class="h-4 w-24 shrink-0" />
  {:else if actor?.deleted || (missingActorIsDeleted && !authorLoading)}
    <strong class={[fallbackClass, 'leading-tight font-semibold text-muted']}>
      <DeletedUserLabel />
    </strong>
  {:else}
    <strong class={[fallbackClass, 'leading-tight font-semibold text-muted']}
      ><bdi>{displayName}</bdi></strong
    >
  {/if}
{/snippet}

{#snippet messageBodyContent()}
  {#if deleted}
    <span class="text-muted italic">{m('room.message.meta.deleted')}</span>
  {:else if body}
    <div bind:this={bodyElement} class="pointer-fine:select-text">
      <MessageContent
        {artifactOwner}
        {body}
        {mentionStore}
        {members}
        {roleHandles}
        {edited}
        {echoedToChannel}
        {viewerLogin}
        {timestampSettings}
        {timestampLocale}
        {onMentionClick}
      />
    </div>
  {/if}
{/snippet}

{#if post}
  <div
    class={['group relative flex flex-col', className]}
    role="article"
    data-event-id={eventId}
    data-presentation="post"
  >
    {@render heading?.()}
    <!-- Touch and context-menu gestures mirror the action row and menu, which are keyboard-reachable buttons. -->
    <!-- svelte-ignore a11y_no_static_element_interactions -->
    <div
      class={['group/msg group/badges forum-post', rowClass]}
      {ontouchstart}
      {ontouchend}
      {ontouchmove}
      {ontouchcancel}
      {oncontextmenu}
      {onmousedown}
      {onmouseup}
      {onmouseleave}
    >
      {@render actorAvatar('shrink-0 self-start', 'message')}
      <div class="flex min-w-0 flex-1 flex-col gap-1">
        {@render prelude?.()}
        <div class="flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-1">
          {#snippet postAccountName(resolvedActor: UserAvatarUserView)}
            <AccountName name={displayName} identity={resolvedActor} badgeSize="md" />
          {/snippet}
          {@render author(postAccountName, 'shrink-0')}
          {@render headerMeta?.()}
        </div>
        <div class="min-w-0 space-y-1">
          {@render messageBodyContent()}
          {@render afterBody?.()}
        </div>
        {@render postFooter?.()}
      </div>
      {@render actions?.()}
    </div>
    <div class="h-px bg-border" role="separator"></div>
  </div>
{:else}
  <div class={['group relative hover:z-10', className]} role="article" data-event-id={eventId}>
    <!-- Touch and context-menu gestures mirror the hover-bar actions, which are keyboard-reachable buttons. -->
    <!-- svelte-ignore a11y_no_static_element_interactions -->
    <div
      class={[
        'group/msg group/badges message-row',
        hasFooter && 'message-row-footer',
        compact && body ? 'items-baseline' : 'items-start',
        rowClass
      ]}
      {ontouchstart}
      {ontouchend}
      {ontouchmove}
      {ontouchcancel}
      {oncontextmenu}
      {onmousedown}
      {onmouseup}
      {onmouseleave}
    >
      {#if compact}
        <div class="flex w-11 shrink-0 items-center justify-center">
          {@render compactLeading?.()}
        </div>
      {:else}
        <div class="w-11 shrink-0"></div>
        {@render actorAvatar(
          ['absolute start-2 z-10', avatarOffset ? 'top-8' : 'top-1'],
          'message'
        )}
      {/if}

      <div class="message-content-stack">
        {@render prelude?.()}

        {#if !compact}
          {#if experimentalFeatures.newMessageHeader.enabled}
            <ExperimentalMessageHeader {author} {displayName} {headerMeta} {timelineClock} />
          {:else}
            {#snippet accountName(resolvedActor: UserAvatarUserView)}
              <AccountName name={displayName} identity={resolvedActor} badgeSize="md" />
            {/snippet}
            <div class="flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-1">
              {@render author(accountName, 'shrink-0')}
              {@render headerMeta?.()}
            </div>
          {/if}
        {/if}

        {@render messageBodyContent()}

        {@render afterBody?.()}
      </div>

      {@render actions?.()}
    </div>
  </div>
{/if}
