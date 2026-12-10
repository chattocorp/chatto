<!--
@component
One topic in the topic list of a Forum room: the title, the author and
creation date, and on the end side the reply count, the last activity, and
the participants. The whole row is a link that opens the topic in the thread
pane. The row of the open topic shows as current.
-->
<script lang="ts">
  import type { RoomThreadRoot } from '@chatto/client/room/roomThreads';
  import { conversationPath, type ConversationStore } from '$lib/navigation/conversationPath';
  import { UnreadDot } from '$lib/ui';
  import { m } from '$lib/i18n/messages';
  import { getLiveDisplayName } from '$lib/state/userProfiles.svelte';
  import ParticipantStack from './ParticipantStack.svelte';
  import { topicParticipants } from './topicParticipants';
  import { topicFallbackTitle } from './topicTitle';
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
    selected = false,
    timeSettings,
    locale
  }: {
    serverId: string;
    roomId: string;
    store: ConversationStore;
    topic: RoomThreadRoot;
    /** The thread pane shows this topic. */
    selected?: boolean;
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
  const participants = $derived(
    topicParticipants(author, topic.event.threadParticipants, PARTICIPANT_LIMIT)
  );
</script>

<a
  href={conversationPath(serverId, roomId, { threadId: topic.id, store })}
  class="flex min-w-0 cursor-pointer items-center gap-3 selectable-list-item px-3 py-2"
  aria-current={selected ? 'page' : undefined}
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
      data-testid="forum-topic-title"
      >{topic.event.threadTitle ?? topicFallbackTitle(topic.event.body ?? '')}</bdi
    >
    <span class="flex min-w-0 items-baseline gap-1 text-muted">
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
  <span class="flex shrink-0 items-center gap-3 text-muted">
    <span
      class="flex items-center gap-1"
      title={m('room.forum.replies_count', { count: topic.event.replyCount })}
    >
      <span class="iconify icon-[uil--comment]" aria-hidden="true"></span>
      <span class="sr-only">{m('room.forum.replies_count', { count: topic.event.replyCount })}</span
      >
      <span aria-hidden="true" data-testid="forum-topic-replies">{topic.event.replyCount}</span>
    </span>
    <time
      class="hidden w-20 text-end @md:inline"
      datetime={lastActivity}
      title={m('room.forum.last_activity', {
        time: formatDateTime(lastActivity, timeSettings, locale)
      })}>{formatRelativeTime(lastActivity, timeSettings, locale)}</time
    >
    <span class="hidden @sm:flex"><ParticipantStack users={participants} /></span>
  </span>
</a>
