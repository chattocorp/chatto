<script lang="ts">
  import ReportMessageModal from './modals/ReportMessageModal.svelte';
  import ServerSignOutModal from './modals/ServerSignOutModal.svelte';
  import { page } from '$app/state';
  import type { ChatModal } from '$lib/modal';
  import AboutChattoModal from './modals/AboutChattoModal.svelte';
  import MotdModal from './modals/MotdModal.svelte';
  import DeleteMessageContentModal from './modals/DeleteMessageContentModal.svelte';
  import AttachmentViewerModal from './modals/AttachmentViewerModal.svelte';
  import ImageViewerModal from './modals/ImageViewerModal.svelte';
  import EditAttachmentDescriptionModal from './modals/EditAttachmentDescriptionModal.svelte';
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
      <MotdModal serverId={modal.serverId} motd={modal.motd} onclose={closeModal} />
    {:else if modal.type === 'serverRecommendation'}
      <ServerRecommendationModal {modal} onclose={closeModal} />
    {:else if modal.type === 'leaveRoom'}
      <LeaveRoomModal {modal} onclose={closeModal} />
    {:else if modal.type === 'removeServer'}
      <RemoveServerModal {modal} onclose={closeModal} />
    {:else if modal.type === 'reportMessage'}
      <ReportMessageModal {modal} onclose={closeModal} />
    {:else if modal.type === 'deleteMessage' || modal.type === 'deleteAttachment' || modal.type === 'deleteLinkPreview'}
      <DeleteMessageContentModal {modal} onclose={closeModal} />
    {:else if modal.type === 'attachmentViewer'}
      <AttachmentViewerModal {modal} onclose={closeModal} />
    {:else if modal.type === 'imageViewer'}
      <ImageViewerModal {modal} onclose={closeModal} />
    {:else if modal.type === 'editAttachmentDescription'}
      <EditAttachmentDescriptionModal {modal} onclose={closeModal} />
    {/if}
  {/key}
{/if}
