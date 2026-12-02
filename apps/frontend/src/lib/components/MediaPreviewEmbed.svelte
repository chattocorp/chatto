<!--
@component

Shows the image or animated GIF of a media link preview inline. Chatto serves a stored
copy, so the reader's browser does not contact the original site. A converted GIF plays
as a muted, looping video, like a GIF attachment; otherwise the original image shows.
The frame keeps the source proportions before the media loads, so the message row does
not change height. Selecting the media opens it in the shared file viewer; the link in the
message text and the context menu still open the original site. The parent owns preview actions.
-->
<script lang="ts">
  import type { MediaPreviewView } from '@chatto/client/timeline/linkPreviews';
  import { m } from '$lib/i18n/messages';
  import { PreviewToolbar, PreviewAction } from '$lib/ui';
  import { pushState } from '$app/navigation';
  import { videoFrameStyle } from '$lib/media/videoFrame';

  let {
    url,
    media,
    title,
    onDismiss,
    showDismiss = true,
    onContextMenu,
    onDelete
  }: {
    /** The previewed link. */
    url: string;
    media: MediaPreviewView;
    title?: string | null;
    onDismiss?: () => void;
    showDismiss?: boolean;
    onContextMenu?: (event: MouseEvent) => void;
    onDelete?: () => void;
  } = $props();

  const frameStyle = $derived(videoFrameStyle(media.width, media.height, true));
  /** The last path segment of the link, for the viewer title and downloads. */
  const filename = $derived.by(() => {
    try {
      const segment = new URL(url).pathname.split('/').filter(Boolean).pop();
      return segment ? decodeURIComponent(segment) : new URL(url).hostname;
    } catch {
      return url;
    }
  });

  function openViewer() {
    pushState('', {
      modal: {
        type: 'linkMediaViewer',
        url: media.url,
        videoUrl: media.videoUrl,
        filename,
        contentType: media.contentType,
        alt: title ?? ''
      }
    });
  }
</script>

<div
  class="group/preview preview-media-frame relative my-1.5 preview-frame"
  style={frameStyle}
  data-testid="link-preview-media"
>
  <button
    type="button"
    onclick={openViewer}
    oncontextmenu={onContextMenu}
    aria-label={m('room.attachment.view_label', { filename: title || filename })}
    class="block h-full w-full cursor-pointer preview-content"
  >
    {#if media.videoUrl}
      <video
        autoplay
        loop
        muted
        playsinline
        data-autoloop
        aria-hidden="true"
        class="block h-full w-full object-contain"
      >
        <source src={media.videoUrl} type="video/mp4" />
      </video>
    {:else}
      <img src={media.url} alt="" loading="lazy" class="block h-full w-full object-contain" />
    {/if}
  </button>
  {#if (showDismiss && onDismiss) || onDelete}
    <PreviewToolbar>
      {#if showDismiss && onDismiss}
        <PreviewAction label={m('preview.dismiss')} icon="icon-[uil--times]" onclick={onDismiss} />
      {:else}
        <PreviewAction label={m('preview.delete')} icon="icon-[uil--times]" onclick={onDelete} />
      {/if}
    </PreviewToolbar>
  {/if}
</div>
