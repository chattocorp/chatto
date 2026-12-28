<!-- @component A member-only notice banner with device-local, revision-scoped dismissal. -->
<script lang="ts">
  import { useRoomWording } from '$lib/render/roomWording';
  import type { MarkdownMentionOptions } from '$lib/components/composer/mentionOptions';
  import type { RoomNoticeStore } from '@chatto/client/room/notice';
  import MessageContent from '$lib/components/MessageContent.svelte';
  import PaneSection from '$lib/components/chat/PaneSection.svelte';
  import { serverStorageKey } from '@chatto/client/storage/serverStorage';
  import { FadeScale, IconButton } from '$lib/ui';
  import RoomNoticePanel from './sidebar/RoomNoticePanel.svelte';
  import { m } from '$lib/i18n/messages';
  import { getReactiveLocale } from '$lib/i18n/state.svelte';
  import {
    formatCompactDateTime,
    formatDateTime,
    timeFormatSettingsFor,
    type TimeFormatSettings
  } from '$lib/utils/formatTime';
  import {
    readNoticeDismissal,
    roomNoticeDismissalKey,
    writeNoticeDismissal
  } from '$lib/storage/roomNoticeDismissal';

  let {
    store,
    serverId,
    viewerId,
    canManage = false,
    mentions,
    timeSettings = timeFormatSettingsFor(undefined)
  }: {
    store: RoomNoticeStore;
    serverId: string;
    viewerId: string;
    canManage?: boolean;
    mentions?: MarkdownMentionOptions;
    timeSettings?: TimeFormatSettings;
  } = $props();

  const wording = useRoomWording();
  const key = $derived(roomNoticeDismissalKey(serverId, viewerId, store.roomId));
  let dismissed = $derived(readNoticeDismissal(key));
  const notice = $derived(store.notice);
  const publishedAt = $derived(notice?.publishedAt?.toDate());
  /** Full date and time for assistive technology and the hover hint. */
  const publicationLabel = $derived(
    publishedAt ? formatDateTime(publishedAt, timeSettings, getReactiveLocale()) : ''
  );
  /** Short visible form: the time today, otherwise the date. */
  const publicationShortLabel = $derived(
    publishedAt ? formatCompactDateTime(publishedAt, timeSettings, getReactiveLocale()) : ''
  );

  function dismiss() {
    dismissed = notice?.publicationId ?? '';
    writeNoticeDismissal(key, dismissed);
  }
</script>

{#snippet banner(open?: () => void)}
  {#if notice?.body && dismissed !== notice.publicationId}
    <FadeScale introOnly class="origin-top inset-shadow-[0_-1px_var(--color-border)]">
      <PaneSection
        label={wording.notice}
        items={[]}
        persistKey={serverStorageKey(
          serverId,
          `viewer:${viewerId}:room:${store.roomId}:noticeCollapsed`
        )}
        maxHeight="min(40dvh, 24rem)"
      >
        {#snippet headerActions()}
          {#if publishedAt}
            <time
              class="me-1 block max-w-24 truncate text-xs text-muted"
              datetime={publishedAt.toISOString()}
              title={publicationLabel}
            >
              <span aria-hidden="true">{publicationShortLabel}</span>
              <span class="sr-only">{publicationLabel}</span>
            </time>
          {/if}
          {#if open}
            <IconButton
              size="header"
              icon="icon-[uil--pen]"
              label={m('common.edit')}
              onclick={open}
            />
          {/if}
          <IconButton
            size="header"
            icon="icon-[uil--times]"
            label={m('room.notice.dismiss')}
            onclick={dismiss}
          />
        {/snippet}
        {#snippet content()}
          <div class="px-2 py-1 text-base text-text select-text" dir="auto">
            <MessageContent
              mentionStore={mentions?.memberStore}
              body={notice.body}
              members={mentions?.members}
              roleHandles={mentions?.roles?.map((role) => role.name)}
              viewerLogin={mentions?.viewerLogin}
              onMentionClick={mentions?.onMentionClick}
            />
          </div>
        {/snippet}
      </PaneSection>
    </FadeScale>
  {/if}
{/snippet}

<!-- Keep one render path across permission changes so privileged mode does not
     remount the banner. The editor also outlives remote notice clears. -->
<RoomNoticePanel {store} {serverId} {canManage} {mentions}>
  {#snippet trigger(open)}{@render banner(open)}{/snippet}
</RoomNoticePanel>
