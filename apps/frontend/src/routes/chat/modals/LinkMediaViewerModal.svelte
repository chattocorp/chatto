<!-- @component
Shows the stored image or GIF of a link preview in the shared file viewer. A converted
GIF plays as a muted, looping video; other images use the zoomable image stage. Download
gives the stored original. The modal container owns its lifetime and history-based dismissal.
-->
<script lang="ts">
  import type { LinkMediaViewerModalState } from '$lib/modal';
  import { m } from '$lib/i18n/messages';
  import { AttachmentModal, ZoomableImage } from '$lib/ui/attachments';
  import LoopVideo from '$lib/media/LoopVideo.svelte';

  let { modal, onclose }: { modal: LinkMediaViewerModalState; onclose: () => void } = $props();
  let failed = $state(false);
</script>

<AttachmentModal
  filename={modal.filename}
  contentType={modal.contentType}
  description={modal.alt || undefined}
  downloadUrl={modal.url}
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
    <ZoomableImage src={modal.url} alt={modal.alt} onerror={() => (failed = true)} />
  {/if}
</AttachmentModal>
