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
  import { pushState } from '$app/navigation';
  import { videoFrameStyle } from '$lib/media/videoFrame';
  import LoopVideo from '$lib/media/LoopVideo.svelte';
  import LinkPreviewFrame, { type LinkPreviewFrameActions } from './LinkPreviewFrame.svelte';

  let {
    url,
    media,
    title,
    ...actions
  }: {
    /** The previewed link. */
    url: string;
    media: MediaPreviewView;
    title?: string | null;
  } & LinkPreviewFrameActions = $props();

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
        type: 'imageViewer',
        src: media.url,
        videoUrl: media.videoUrl,
        filename,
        contentType: media.contentType,
        alt: title ?? ''
      }
    });
  }
</script>

<LinkPreviewFrame testid="link-preview-media" mediaStyle={frameStyle} {...actions}>
  <button
    type="button"
    onclick={openViewer}
    aria-label={m('room.attachment.view_label', { filename: title || filename })}
    class="block h-full w-full cursor-pointer preview-content"
  >
    {#if media.videoUrl}
      <LoopVideo
        src={media.videoUrl}
        aria-hidden="true"
        class="block h-full w-full object-contain"
      />
    {:else}
      <img src={media.url} alt="" loading="lazy" class="block h-full w-full object-contain" />
    {/if}
  </button>
</LinkPreviewFrame>
