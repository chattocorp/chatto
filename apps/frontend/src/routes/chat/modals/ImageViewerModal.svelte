<!-- @component
Shows one image from shallow route state in the shared file viewer: a local diagram
snapshot or the stored media of a link preview. A converted GIF plays as a muted,
looping video; other images use the zoomable image stage. Download gives the image
source. The modal container owns its lifetime and history-based dismissal.
-->
<script lang="ts">
  import type { ImageViewerModalState } from '$lib/modal';
  import { m } from '$lib/i18n/messages';
  import { AttachmentModal, ZoomableImage } from '$lib/ui/attachments';
  import { svgDataUrl } from '$lib/svgAnimationFrame';
  import LoopVideo from '$lib/media/LoopVideo.svelte';

  let { modal, onclose }: { modal: ImageViewerModalState; onclose: () => void } = $props();
  let failed = $state(false);
  // Keep the encoded copy only while the viewer is mounted, outside history state.
  const src = $derived(modal.svgSource === undefined ? modal.src : svgDataUrl(modal.svgSource));
</script>

<AttachmentModal
  filename={modal.filename}
  contentType={modal.contentType}
  description={modal.alt || undefined}
  downloadUrl={src}
  imageViewer={!modal.videoUrl}
  error={failed ? m('room.attachment.html_viewer.preview_failed') : null}
  ondownload={(event) => event.stopPropagation()}
  {onclose}
>
  {#if modal.videoUrl}
    <LoopVideo
      src={modal.videoUrl}
      class="mx-auto block max-h-full max-w-full object-contain"
      onsourceerror={() => (failed = true)}
    />
  {:else}
    <ZoomableImage
      {src}
      alt={modal.alt}
      svgSource={modal.svgSource}
      onerror={() => (failed = true)}
    />
  {/if}
</AttachmentModal>
