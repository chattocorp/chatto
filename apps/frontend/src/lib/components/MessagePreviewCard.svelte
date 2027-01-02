<!--
@component

Displays a preview card for a Chatto message link (e.g. pasted in the composer
or embedded in a posted message). The message is fetched through the appropriate
instance's Connect timeline API; if it can't be loaded (not found, no permission,
unknown instance) the component renders nothing. A reconnect keeps the loaded
preview on screen.

**Props:**
- `link` — Parsed MessageLink from `$lib/chatLinks`.
- `onDismiss` — Shows a dismiss button that calls it (composer only).
- `compact` — Limits the message body to about one line and shows attachments
  as one text line, for the composer (default: false). The composer must stay
  short above a software keyboard.
-->
<script lang="ts">
  import { listedRoom, roomNameById } from '$lib/render/roomName';
  import { formatAccountName } from '@chatto/client/timeline/accountName';
  import { serverUi } from '$lib/state/servers/serverUi';
  import AccountName from '$lib/components/users/AccountName.svelte';
  import { ImageFitMode } from '@chatto/api-types/api/v1/common_pb';
  import { skipToken } from '@tanstack/svelte-query';
  import { goto } from '$app/navigation';
  import { buildMessageLinkPath, type MessageLink } from '$lib/chatLinks';
  import { SvelteMap, SvelteSet } from 'svelte/reactivity';
  import { m } from '$lib/i18n/messages';
  import { messagePreviewText } from '$lib/render/messagePreviewText';
  import { formatDateTime, timeFormatSettingsFor } from '$lib/utils/formatTime';
  import { createQuery } from '$lib/query/client';
  import {
    fetchMessagePreview,
    messagePreviewQueryKey,
    withRefreshedPreviewUrls,
    type MessagePreview,
    type MessagePreviewAttachment
  } from '$lib/query/messagePreview';
  import { serverRegistry, serverConnectionManager } from '$lib/client';
  import { getLiveDisplayName } from '$lib/state/userProfiles.svelte';
  import { createAttachmentAPI } from '@chatto/client/api/attachments';
  import {
    assetUrlNeedsRefresh,
    earliestAssetUrlRefreshAt,
    refreshAttachmentUrlsForAssets,
    withAssetUrlRetryParam
  } from '@chatto/client/attachments/attachmentUrls';
  import { useExpiringAssetUrlRefresh } from '$lib/attachments/useExpiringAssetUrlRefresh.svelte';
  import { ScrollFader, PreviewToolbar, PreviewAction } from '$lib/ui';
  import MessageContent from './MessageContent.svelte';
  import UserAvatar from './UserAvatar.svelte';
  import DeletedUserLabel from './DeletedUserLabel.svelte';

  let {
    link,
    onDismiss,
    compact = false
  }: {
    link: MessageLink;
    onDismiss?: () => void;
    compact?: boolean;
  } = $props();

  const thumbnailRetrySalts = new SvelteMap<string, number>();
  let refreshPromise: Promise<void> | null = null;
  const failedThumbnailRefreshes = new SvelteSet<string>();
  const brokenThumbnailIds = new SvelteSet<string>();
  const PREVIEW_THUMBNAIL_REFRESH = {
    width: 120,
    height: 120,
    fit: ImageFitMode.COVER
  };

  // A registered server always has a store and a connection. Sign-out and
  // account changes replace both, and the new connection has a new query scope.
  const store = $derived(link.serverId ? serverRegistry.tryGetStore(link.serverId) : undefined);
  const connection = $derived(
    store && link.serverId ? serverConnectionManager.getClient(link.serverId) : undefined
  );

  const previewQuery = createQuery(() => {
    const { serverId, roomId, messageId } = link;
    const target = serverId && connection ? { serverId, client: connection } : null;
    return {
      queryKey: target
        ? messagePreviewQueryKey(target.serverId, target.client, roomId, messageId)
        : ['message-preview', 'unavailable'],
      queryFn: target
        ? ({ signal }: { signal: AbortSignal }) =>
            fetchMessagePreview(target.serverId, target.client, roomId, messageId, signal)
        : skipToken,
      // Drop the preview when the last card that shows it unmounts.
      gcTime: 0
    };
  });

  // Thumbnail URLs refreshed for the loaded preview. A reload of the preview
  // brings its own URLs and replaces these.
  let refreshed = $state.raw<{ source: MessagePreview; preview: MessagePreview } | null>(null);

  // Show nothing while loading and when the message can't be loaded (not
  // found, no permission, unknown server).
  const preview = $derived.by((): MessagePreview | null => {
    const loaded = previewQuery.data ?? null;
    return refreshed && refreshed.source === loaded ? refreshed.preview : loaded;
  });

  const spaceName = $derived(
    link.serverId ? (serverRegistry.getServer(link.serverId)?.name ?? null) : null
  );
  const roomName = $derived(
    store && link.roomId && listedRoom(serverUi(store).navigation, link.roomId)
      ? roomNameById(serverUi(store).navigation, link.roomId, null) || null
      : null
  );

  function previewThumbnailUrl(attachment: MessagePreviewAttachment): string | null {
    if (brokenThumbnailIds.has(attachment.id)) return null;
    const thumbnailAssetUrl = attachment.contentType.startsWith('video/')
      ? (attachment.videoThumbnailAssetUrl ?? attachment.thumbnailAssetUrl)
      : attachment.thumbnailAssetUrl;
    if (!thumbnailAssetUrl) return null;
    const salt = thumbnailRetrySalts.get(attachment.id);
    return salt ? withAssetUrlRetryParam(thumbnailAssetUrl.url, salt) : thumbnailAssetUrl.url;
  }

  const displayName = $derived(
    preview?.actor
      ? getLiveDisplayName(preview.actor.id, preview.actor.displayName || preview.actor.login)
      : null
  );

  const bodyMarkdown = $derived(
    preview ? messagePreviewText(preview.body, preview.attachments.length, preview.hasUI) : ''
  );
  const hasBody = $derived(bodyMarkdown.trim().length > 0);

  function attachmentLabel(contentType: string): string {
    if (contentType.startsWith('image/')) return m('message_preview.attachment_image');
    if (contentType.startsWith('video/')) return m('message_preview.attachment_video');
    if (contentType.startsWith('audio/')) return m('message_preview.attachment_audio');
    return m('message_preview.attachment_file');
  }

  const nextThumbnailRefreshAt = $derived.by(() =>
    earliestAssetUrlRefreshAt(
      preview?.attachments.flatMap((a) => [a.thumbnailAssetUrl, a.videoThumbnailAssetUrl]) ?? []
    )
  );

  function hasStaleThumbnailUrl() {
    return (
      preview?.attachments.some(
        (attachment) =>
          assetUrlNeedsRefresh(attachment.thumbnailAssetUrl) ||
          assetUrlNeedsRefresh(attachment.videoThumbnailAssetUrl)
      ) ?? false
    );
  }

  async function refreshPreviewAttachmentUrls(): Promise<void> {
    const source = previewQuery.data;
    if (!preview || !source || refreshPromise) return refreshPromise ?? undefined;
    if (!connection || !link.serverId) return undefined;

    const current = preview;
    const serverId = link.serverId;
    refreshPromise = refreshAttachmentUrlsForAssets(
      connection.getAPI(createAttachmentAPI),
      link.roomId,
      current.attachments.map((attachment) => attachment.id),
      PREVIEW_THUMBNAIL_REFRESH
    )
      .then((freshUrls) => {
        // Ignore URLs for a preview that was reloaded or replaced meanwhile.
        if (freshUrls.size === 0 || previewQuery.data !== source) return;
        refreshed = { source, preview: withRefreshedPreviewUrls(serverId, current, freshUrls) };
      })
      .catch(() => {
        // Fail silently — the preview can still render text and file labels.
      })
      .finally(() => {
        refreshPromise = null;
      });

    return refreshPromise;
  }

  function refreshAfterThumbnailError(attachment: MessagePreviewAttachment) {
    if (failedThumbnailRefreshes.has(attachment.id)) {
      brokenThumbnailIds.add(attachment.id);
      return;
    }
    failedThumbnailRefreshes.add(attachment.id);
    refreshPreviewAttachmentUrls().then(() => {
      thumbnailRetrySalts.set(attachment.id, Date.now());
    });
  }

  function openPreview(event: MouseEvent) {
    if (!preview) return;
    if (event.defaultPrevented) return;

    const target = event.target as HTMLElement;
    if (target.closest('a, button')) return;

    navigateToPreview();
  }

  function handlePreviewKeydown(event: KeyboardEvent) {
    if (!preview) return;
    if (event.target !== event.currentTarget) return;
    if (event.key !== 'Enter' && event.key !== ' ') return;

    event.preventDefault();
    navigateToPreview();
  }

  function navigateToPreview() {
    if (!preview || !link.serverId) return;
    goto(buildMessageLinkPath(link.serverId, link.roomId, link.messageId, link.threadRootEventId));
  }

  useExpiringAssetUrlRefresh({
    getRefreshAt: () => nextThumbnailRefreshAt,
    hasStaleUrl: hasStaleThumbnailUrl,
    refresh: refreshPreviewAttachmentUrls,
    errorMessage: 'Failed to refresh message preview attachment URLs'
  });
</script>

{#if preview}
  <div
    role="link"
    tabindex="0"
    aria-label={displayName
      ? m('message_preview.open_linked_message_from', {
          name: formatAccountName(displayName, preview.actor)
        })
      : m('message_preview.open_linked_message')}
    data-testid="message-preview-card"
    class="group/preview relative my-1.5 flex w-full max-w-[min(32rem,100%)] cursor-pointer flex-col gap-1 preview-frame text-sm"
    onclick={openPreview}
    onkeydown={handlePreviewKeydown}
  >
    <div class="flex min-w-0 items-center gap-2 px-2 py-1.5 preview-actions-clearance">
      <div class="flex min-w-0 items-center gap-2">
        {#if preview.actor && !preview.actor.deleted}
          <UserAvatar user={preview.actor} size="xs" />
          <AccountName
            name={displayName ?? ''}
            identity={preview.actor}
            class="text-sm font-medium"
          />
        {:else}
          <span class="truncate text-sm font-medium text-muted"><DeletedUserLabel /></span>
        {/if}
      </div>
      <time datetime={preview.createdAt} class="ms-auto min-w-0 text-end text-xs text-muted"
        >{formatDateTime(
          preview.createdAt,
          timeFormatSettingsFor(store?.currentUser.user?.settings)
        )}</time
      >
      <span class="iconify icon-[uil--comment-alt-message] shrink-0 text-muted" aria-hidden="true"
      ></span>
    </div>
    <div class="flex min-w-0 flex-col preview-content">
      {#if hasBody}
        <ScrollFader
          top
          bottom
          fill={false}
          fadeHeight="h-5"
          fadeColorClass="from-background via-background/80"
          scrollClass={compact ? 'max-h-12' : 'max-h-32'}
        >
          <div class="px-3 py-2.5 text-sm leading-relaxed pointer-fine:select-text">
            <MessageContent
              emojiSource={store ?? null}
              body={bodyMarkdown}
              viewerLogin={store?.currentUser.user?.login}
            />
          </div>
        </ScrollFader>
      {/if}
      {#if preview.attachments.length > 0 && compact}
        <div
          class="truncate border-t border-border/70 px-3 py-1.5 text-xs text-muted"
          data-testid="message-preview-attachment-summary"
        >
          {preview.attachments.length === 1
            ? attachmentLabel(preview.attachments[0].contentType)
            : m('message_preview.attachments_count', { count: preview.attachments.length })}
        </div>
      {:else if preview.attachments.length > 0}
        <div
          class={[
            'flex items-center gap-2 border-t border-border/70 px-3 py-2',
            hasBody ? 'bg-surface/60' : ''
          ]}
        >
          {#each preview.attachments.slice(0, 4) as attachment (attachment.id)}
            {@const thumbnailUrl = previewThumbnailUrl(attachment)}
            {#if thumbnailUrl}
              <div class="relative h-12 w-12 shrink-0 preview-thumbnail">
                <img
                  src={thumbnailUrl}
                  alt={attachment.description || attachment.filename}
                  class="h-full w-full object-cover"
                  onerror={() => refreshAfterThumbnailError(attachment)}
                />
                {#if attachment.contentType.startsWith('video/')}
                  <span
                    class="absolute inset-0 flex items-center justify-center bg-black/15 text-white"
                    aria-hidden="true"
                  >
                    <span
                      class="iconify icon-[uil--play] flex h-6 w-6 items-center justify-center rounded-full bg-black/55 text-sm shadow-sm"
                      aria-hidden="true"
                    ></span>
                  </span>
                {/if}
              </div>
            {:else}
              <div
                class="flex h-12 w-12 items-center justify-center preview-thumbnail text-xs text-muted"
              >
                {#if attachment.contentType.startsWith('video/')}
                  <span class="iconify icon-[uil--play] text-lg" aria-hidden="true"></span>
                {:else}
                  {attachmentLabel(attachment.contentType)}
                {/if}
              </div>
            {/if}
          {/each}
          {#if preview.attachments.length > 4}
            <span class="text-xs text-muted">+{preview.attachments.length - 4}</span>
          {/if}
          {#if !hasBody}
            <span class="text-xs text-muted">
              {preview.attachments.length === 1
                ? attachmentLabel(preview.attachments[0].contentType)
                : m('message_preview.attachments_count', {
                    count: preview.attachments.length
                  })}
            </span>
          {/if}
        </div>
      {/if}
    </div>
    {#if spaceName || roomName}
      <div class="flex min-w-0 items-center gap-2 px-2 py-1.5 text-muted">
        <span class="iconify icon-[uil--comments] shrink-0" aria-hidden="true"></span>
        <span class="min-w-0 flex-1 truncate">
          {#if roomName}<bdi>{roomName}</bdi>{/if}
          {#if spaceName && roomName}&nbsp;·&nbsp;{/if}
          {#if spaceName}<bdi>{spaceName}</bdi>{/if}
        </span>
        <span class="iconify icon-[uil--arrow-up-right] shrink-0" aria-hidden="true"></span>
      </div>
    {/if}
    {#if onDismiss}
      <PreviewToolbar>
        <PreviewAction onclick={onDismiss} label={m('preview.dismiss')} icon="icon-[uil--times]" />
      </PreviewToolbar>
    {/if}
  </div>
{/if}
