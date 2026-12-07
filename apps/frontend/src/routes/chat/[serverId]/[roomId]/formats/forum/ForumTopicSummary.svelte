<!--
@component
The summary under the opening post of a topic: when the topic started, when
the last reply came, the reply count, and the participants. It uses only the
thread summary of the root message (FDR-070).
-->
<script lang="ts">
  import type { UserAvatarUserView } from '@chatto/client/timeline/users';
  import { m } from '$lib/i18n/messages';
  import {
    formatDate,
    formatDateTime,
    formatRelativeTime,
    type TimeFormatSettings
  } from '$lib/utils/formatTime';
  import ParticipantStack from './ParticipantStack.svelte';
  import { topicParticipants } from './topicParticipants';

  let {
    createdAt,
    lastReplyAt,
    replyCount,
    author,
    threadParticipants,
    timeSettings,
    locale
  }: {
    createdAt: string;
    lastReplyAt: string | null;
    replyCount: number;
    /** Author of the opening post. The stack shows the author first. */
    author: UserAvatarUserView | null;
    threadParticipants: readonly UserAvatarUserView[];
    timeSettings: TimeFormatSettings;
    locale: string;
  } = $props();

  const PARTICIPANT_LIMIT = 6;

  const participants = $derived(topicParticipants(author, threadParticipants, PARTICIPANT_LIMIT));
</script>

<section
  class="mt-2 flex flex-wrap gap-x-6 gap-y-2 rounded-md bg-surface px-3 py-2 text-xs"
  aria-label={m('room.forum.summary_label')}
  data-testid="forum-topic-summary"
>
  <div class="flex flex-col">
    <span class="text-muted">{m('room.forum.summary_created')}</span>
    <time
      class="text-text"
      datetime={createdAt}
      title={formatDateTime(createdAt, timeSettings, locale)}
      >{formatDate(createdAt, timeSettings, locale)}</time
    >
  </div>
  {#if lastReplyAt}
    <div class="flex flex-col">
      <span class="text-muted">{m('room.forum.summary_last_reply')}</span>
      <time
        class="text-text"
        datetime={lastReplyAt}
        title={formatDateTime(lastReplyAt, timeSettings, locale)}
        >{formatRelativeTime(lastReplyAt, timeSettings, locale)}</time
      >
    </div>
  {/if}
  <div class="flex flex-col">
    <span class="text-muted">{m('room.forum.summary_replies')}</span>
    <span class="text-text" data-testid="forum-topic-summary-replies">{replyCount}</span>
  </div>
  {#if participants.length > 0}
    <div class="flex flex-col gap-0.5">
      <span class="text-muted">{m('room.forum.summary_participants')}</span>
      <ParticipantStack users={participants} />
      <span class="sr-only">
        {participants.map((user) => user.displayName || user.login).join(', ')}
      </span>
    </div>
  {/if}
</section>
