<script lang="ts">
  import { membershipActivity } from '$lib/render/roomWording';
  import AccountName from '$lib/components/users/AccountName.svelte';
  import AccountNameTokens from '$lib/components/users/AccountNameTokens.svelte';
  import { accountNameToken } from '@chatto/client/timeline/accountName';
  import SystemEventUserTrigger from './SystemEventUserTrigger.svelte';
  import {
    TimelineEventKind,
    timelineEventKind,
    type TimelineEventView
  } from '@chatto/client/timeline/timelineEvents';
  import type { UserAvatarUserView } from '@chatto/client/timeline/users';
  import UserAvatar from '$lib/components/UserAvatar.svelte';
  import { getLiveDisplayName } from '$lib/state/userProfiles.svelte';
  import DeletedUserLabel from '$lib/components/DeletedUserLabel.svelte';
  import { m } from '$lib/i18n/messages';
  import { threadingModeLabel } from '$lib/roomThreadingMode';

  let {
    isConversation = false,
    event,
    activeCallId = null,
    onOpenCall,
    onOpenUser
  }: {
    isConversation?: boolean;
    event: TimelineEventView;
    activeCallId?: string | null;
    onOpenCall?: () => void;
    /** Opens the user context menu for the actor; names stay static when unset. */
    onOpenUser?: (user: UserAvatarUserView, anchorRect: DOMRect) => void;
  } = $props();

  type Subject = {
    id: string;
    name: string;
    user: UserAvatarUserView | null;
  };

  function displayName(user: UserAvatarUserView): string {
    return getLiveDisplayName(user.id, user.displayName || user.login);
  }

  const subject = $derived.by<Subject>(() => {
    const actor = event.actor ?? null;
    if (actor && !actor.deleted) {
      return { id: actor.id, name: displayName(actor), user: actor };
    }

    return { id: event?.actorId ?? 'unknown', name: m('common.deleted_user'), user: null };
  });

  const eventKind = $derived(timelineEventKind(event.event));
  const recipient = $derived(
    event.event.kind === TimelineEventKind.RoomInvitationCreated ? event.event.recipient : null
  );
  const added = $derived(event.event.kind === TimelineEventKind.UserJoinedRoom);
  const changedBy = $derived(
    event.event.kind === TimelineEventKind.UserJoinedRoom
      ? event.event.addedBy
      : event.event.kind === TimelineEventKind.UserLeftRoom
        ? event.event.removedBy
        : undefined
  );

  const action = $derived.by(() => {
    switch (eventKind) {
      case TimelineEventKind.UserJoinedRoom:
        return membershipActivity('join', 1, isConversation);
      case TimelineEventKind.UserLeftRoom:
        return membershipActivity('leave', 1, isConversation);
      case TimelineEventKind.RoomArchived:
        return m(isConversation ? 'room.conversation.archived' : 'room.system_events.archived');
      case TimelineEventKind.RoomUnarchived:
        return m(isConversation ? 'room.conversation.unarchived' : 'room.system_events.unarchived');
      case TimelineEventKind.CallStarted:
        return m(
          isConversation ? 'room.conversation.call_started' : 'room.system_events.call_started'
        );
      case TimelineEventKind.RoomThreadingModeChanged:
        return event.event.kind === TimelineEventKind.RoomThreadingModeChanged
          ? m('room.system_events.threading_mode_changed', {
              mode: threadingModeLabel(event.event.threadingMode)
            })
          : null;
      default:
        return null;
    }
  });

  const isDeletedJoinLeave = $derived(
    !subject.user &&
      (eventKind === TimelineEventKind.UserJoinedRoom ||
        eventKind === TimelineEventKind.UserLeftRoom)
  );

  const isActiveCallStart = $derived(
    event.event.kind === TimelineEventKind.CallStarted &&
      event.event.callId === activeCallId &&
      onOpenCall !== undefined
  );
</script>

{#if eventKind === TimelineEventKind.CallEnded}
  <div class="mt-4 flex items-center gap-4 px-2 desktop-presentation:px-4" data-event-id={event.id}>
    <div class="flex w-11 shrink-0 items-center justify-center text-muted">
      <span class="iconify icon-[uil--phone-slash] text-base" aria-hidden="true"></span>
    </div>
    <span class="text-sm text-muted">{m('room.system_events.call_ended')}</span>
  </div>
{:else if recipient && !recipient.deleted && subject.user}
  <div class="mt-4 flex items-center gap-4 px-2 desktop-presentation:px-4" data-event-id={event.id}>
    <div class="flex w-11 shrink-0 items-center justify-center text-muted">
      <span class="iconify icon-[uil--user-plus] text-base" aria-hidden="true"></span>
    </div>
    <span class="text-sm text-muted">
      <AccountNameTokens
        text={m(
          isConversation ? 'room.conversation.invited' : 'room.system_events.invited_member',
          {
            sender: accountNameToken(0),
            recipient: accountNameToken(1)
          }
        )}
        accounts={[
          { name: subject.name, identity: subject.user },
          { name: displayName(recipient), identity: recipient }
        ]}
      />
    </span>
  </div>
{:else if changedBy !== undefined && (added || subject.user)}
  <div class="mt-4 flex items-center gap-4 px-2 desktop-presentation:px-4" data-event-id={event.id}>
    <div class="flex w-11 shrink-0 items-center justify-center text-muted">
      <span
        class={['iconify text-base', added ? 'icon-[uil--user-plus]' : 'icon-[uil--user-minus]']}
        aria-hidden="true"
      ></span>
    </div>
    <span class="text-sm text-muted">
      <AccountNameTokens
        text={added
          ? m('room.system_events.added_member', {
              sender: accountNameToken(0),
              member: accountNameToken(1)
            })
          : m('room.system_events.removed_member', {
              remover: accountNameToken(0),
              member: accountNameToken(1)
            })}
        accounts={[
          {
            name:
              changedBy && !changedBy.deleted ? displayName(changedBy) : m('common.unknown_user'),
            identity: changedBy
          },
          { name: subject.name, identity: subject.user }
        ]}
      />
    </span>
  </div>
{:else if action && !isDeletedJoinLeave}
  <div class="mt-4 flex items-center gap-4 px-2 desktop-presentation:px-4" data-event-id={event.id}>
    <!-- Avatar column (w-11 matches MessageEvent avatar width) -->
    <div class="flex w-11 shrink-0 items-center justify-center">
      {#if subject.user}
        <SystemEventUserTrigger user={subject.user} {onOpenUser} class="flex rounded-full">
          <UserAvatar user={subject.user} size="xs" />
        </SystemEventUserTrigger>
      {:else}
        <!-- Deleted user placeholder -->
        <div
          class="flex h-5 w-5 items-center justify-center rounded-full bg-surface-emphasized text-muted"
        >
          <span class="iconify icon-[uil--user-times] text-xs" aria-hidden="true"></span>
        </div>
      {/if}
    </div>

    <span class="text-sm text-muted">
      {#if subject.user}
        <SystemEventUserTrigger
          user={subject.user}
          {onOpenUser}
          class="max-w-full hover:text-text hover:underline"
        >
          <AccountName name={subject.name} identity={subject.user} badgeSize="md" />
        </SystemEventUserTrigger>
      {:else}
        <DeletedUserLabel />
      {/if}
      {action}
      {#if isActiveCallStart}
        <span aria-hidden="true" class="mx-1">·</span>
        <button
          type="button"
          class="cursor-pointer underline decoration-dotted underline-offset-2 hover:text-text"
          onclick={onOpenCall}
        >
          {m('voice.join_call')}
        </button>
      {/if}
    </span>
  </div>
{/if}
