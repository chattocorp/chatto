<!--
@component
The summary under the opening post of a topic: when the topic started, when
the last reply came, the reply count, and the participants. It uses only the
thread summary of the root message (FDR-070).
-->
<script lang="ts">
  import type { UserAvatarUserView } from '@chatto/client/timeline/users';
  import { m } from '$lib/i18n/messages';
  import { InfoRow } from '$lib/ui';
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

<!-- InfoRows on the pane, as in a profile: a muted label and a base-size value. -->
<section
  class="@container mt-1 info-row-list"
  aria-label={m('room.forum.summary_label')}
  data-testid="forum-topic-summary"
>
  <div class="flex flex-col @md:grid @md:grid-cols-2">
    <InfoRow icon="icon-[uil--calendar-alt]">
      <span class="text-muted">{m('room.forum.summary_created')}</span>
      <time datetime={createdAt} title={formatDateTime(createdAt, timeSettings, locale)}
        >{formatDate(createdAt, timeSettings, locale)}</time
      >
    </InfoRow>
    {#if lastReplyAt}
      <InfoRow icon="icon-[uil--clock-three]">
        <span class="text-muted">{m('room.forum.summary_last_reply')}</span>
        <time datetime={lastReplyAt} title={formatDateTime(lastReplyAt, timeSettings, locale)}
          >{formatRelativeTime(lastReplyAt, timeSettings, locale)}</time
        >
      </InfoRow>
    {/if}
    <InfoRow icon="icon-[uil--comment]">
      <span class="text-muted">{m('room.forum.summary_replies')}</span>
      <span data-testid="forum-topic-summary-replies">{replyCount}</span>
    </InfoRow>
    {#if participants.length > 0}
      <InfoRow icon="icon-[uil--users-alt]">
        <span class="flex items-center gap-2">
          <span class="text-muted">{m('room.forum.summary_participants')}</span>
          <ParticipantStack users={participants} />
          <span class="sr-only">
            {participants.map((user) => user.displayName || user.login).join(', ')}
          </span>
        </span>
      </InfoRow>
    {/if}
  </div>
</section>
