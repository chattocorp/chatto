<script lang="ts">
  import ServerSignOutModal from './modals/ServerSignOutModal.svelte';
  import { page } from '$app/state';
  import type { ChatModal } from '$lib/modal';
  import AboutChattoModal from './modals/AboutChattoModal.svelte';
  import MotdModal from './modals/MotdModal.svelte';
  import DeleteMessageContentModal from './modals/DeleteMessageContentModal.svelte';
  import AttachmentViewerModal from './modals/AttachmentViewerModal.svelte';
  import RenderedImageViewerModal from './modals/RenderedImageViewerModal.svelte';
  import LinkMediaViewerModal from './modals/LinkMediaViewerModal.svelte';
  import EditAttachmentDescriptionModal from './modals/EditAttachmentDescriptionModal.svelte';
  import HtmlViewerModal from './modals/HtmlViewerModal.svelte';
  import LeaveRoomModal from './modals/LeaveRoomModal.svelte';
  import RemoveServerModal from './modals/RemoveServerModal.svelte';
  import ServerRecommendationModal from './modals/ServerRecommendationModal.svelte';

  const modal = $derived(page.state.modal);

  function closeModalFor(expectedModal: ChatModal) {
    return () => {
      if (page.state.modal === expectedModal) history.back();
    };
  }
</script>

{#if modal}
  {#key modal}
    {@const closeModal = closeModalFor(modal)}
    {#if modal.type === 'aboutChatto'}
      <AboutChattoModal onclose={closeModal} />
    {:else if modal.type === 'serverSignOut'}
      <ServerSignOutModal serverId={modal.serverId} onclose={closeModal} />
    {:else if modal.type === 'motd'}
      <MotdModal motd={modal.motd} onclose={closeModal} />
    {:else if modal.type === 'serverRecommendation'}
      <ServerRecommendationModal {modal} onclose={closeModal} />
    {:else if modal.type === 'leaveRoom'}
      <LeaveRoomModal {modal} onclose={closeModal} />
    {:else if modal.type === 'removeServer'}
      <RemoveServerModal {modal} onclose={closeModal} />
    {:else if modal.type === 'deleteMessage' || modal.type === 'deleteAttachment' || modal.type === 'deleteLinkPreview'}
      <DeleteMessageContentModal {modal} onclose={closeModal} />
    {:else if modal.type === 'attachmentViewer'}
      <AttachmentViewerModal {modal} onclose={closeModal} />
    {:else if modal.type === 'renderedImageViewer'}
      <RenderedImageViewerModal {modal} onclose={closeModal} />
    {:else if modal.type === 'linkMediaViewer'}
      <LinkMediaViewerModal {modal} onclose={closeModal} />
    {:else if modal.type === 'editAttachmentDescription'}
      <EditAttachmentDescriptionModal {modal} onclose={closeModal} />
    {:else if modal.type === 'htmlViewer'}
      <HtmlViewerModal {modal} onclose={closeModal} />
    {/if}
  {/key}
{/if}
