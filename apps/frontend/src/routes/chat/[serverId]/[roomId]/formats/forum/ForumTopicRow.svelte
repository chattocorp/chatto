<!--
@component
One topic in the topic list of a Forum room: the title, the author and
creation date, and on the end side the reply count, the last activity, and
the participants. The whole row is a link to the topic page.
-->
<script lang="ts">
  import type { RoomThreadRoot } from '@chatto/client/room/roomThreads';
  import type { UserAvatarUserView } from '@chatto/client/timeline/users';
  import UserAvatar from '$lib/components/UserAvatar.svelte';
  import { conversationPath, type ConversationStore } from '$lib/navigation/conversationPath';
  import { UnreadDot } from '$lib/ui';
  import { m } from '$lib/i18n/messages';
  import { getLiveDisplayName } from '$lib/state/userProfiles.svelte';
  import {
    formatCompactDateTime,
    formatDateTime,
    formatRelativeTime,
    type TimeFormatSettings
  } from '$lib/utils/formatTime';

  let {
    serverId,
    roomId,
    store,
    topic,
    timeSettings,
    locale
  }: {
    serverId: string;
    roomId: string;
    store: ConversationStore;
    topic: RoomThreadRoot;
    timeSettings: TimeFormatSettings;
    locale: string;
  } = $props();

  const PARTICIPANT_LIMIT = 3;

  const unread = $derived(topic.event.viewerHasUnreadThread === true);
  const author = $derived(topic.actor && !topic.actor.deleted ? topic.actor : null);
  const authorName = $derived(
    topic.actor?.deleted
      ? m('common.deleted_user')
      : author
        ? getLiveDisplayName(author.id, author.displayName || author.login || '')
        : m('common.unknown_user')
  );
  const lastActivity = $derived(topic.event.lastReplyAt ?? topic.createdAt);
  // The root author starts the topic. Reply authors follow in the server's order.
  const participants = $derived.by(() => {
    const people: UserAvatarUserView[] = author ? [author] : [];
    for (const user of topic.event.threadParticipants) {
      if (!user.deleted && !people.some((person) => person.id === user.id)) people.push(user);
    }
    return people.slice(0, PARTICIPANT_LIMIT);
  });
</script>

<a
  href={conversationPath(serverId, roomId, { threadId: topic.id, store })}
  class="flex min-w-0 cursor-pointer items-center gap-3 selectable-list-item px-3 py-2"
  data-testid="forum-topic-row"
  data-topic-state={unread ? 'unread' : 'read'}
>
  <span class="flex w-2 shrink-0 justify-center">
    {#if unread}
      <UnreadDot color="action" testid="forum-topic-unread" />
      <span class="sr-only">{m('room.forum.unread_topic')}</span>
    {/if}
  </span>
  <span class="flex min-w-0 flex-1 flex-col">
    <bdi
      dir="auto"
      class={['truncate', unread ? 'font-semibold text-text-top' : 'text-text']}
      data-testid="forum-topic-title">{topic.event.threadTitle ?? ''}</bdi
    >
    <span class="flex min-w-0 items-baseline gap-1 text-xs text-muted">
      <bdi class="min-w-0 truncate">{authorName}</bdi>
      <span aria-hidden="true">·</span>
      <time
        class="shrink-0"
        datetime={topic.createdAt}
        title={formatDateTime(topic.createdAt, timeSettings, locale)}
        >{formatCompactDateTime(topic.createdAt, timeSettings, locale)}</time
      >
    </span>
  </span>
  <span class="flex shrink-0 items-center gap-3 text-xs text-muted">
    <span
      class="flex items-center gap-1"
      title={m('room.forum.replies_count', { count: topic.event.replyCount })}
    >
      <span class="iconify icon-[uil--comment] text-sm" aria-hidden="true"></span>
      <span class="sr-only">{m('room.forum.replies_count', { count: topic.event.replyCount })}</span
      >
      <span aria-hidden="true" data-testid="forum-topic-replies">{topic.event.replyCount}</span>
    </span>
    <time
      class="hidden w-16 text-end @md:inline"
      datetime={lastActivity}
      title={m('room.forum.last_activity', {
        time: formatDateTime(lastActivity, timeSettings, locale)
      })}>{formatRelativeTime(lastActivity, timeSettings, locale)}</time
    >
    <span class="hidden items-center @sm:flex" aria-hidden="true">
      {#each participants as participant, index (participant.id)}
        <UserAvatar
          user={participant}
          size="compact"
          class={index > 0 ? '-ms-2 ring-2 ring-background' : 'ring-2 ring-background'}
        />
      {/each}
    </span>
  </span>
</a>
