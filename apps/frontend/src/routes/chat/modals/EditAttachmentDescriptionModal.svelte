<!--
@component

Edits the description of one message attachment.
-->
<script lang="ts">
  import { errorMessage } from '$lib/utils/errorMessage';
  import type { EditAttachmentDescriptionModalState } from '$lib/modal';
  import { createMessageAPI } from '@chatto/client/api/messages';
  import { serverConnectionManager, serverRegistry } from '$lib/client';
  import { m } from '$lib/i18n/messages';
  import AttachmentDescriptionDialog from '$lib/components/AttachmentDescriptionDialog.svelte';

  let {
    modal,
    onclose
  }: {
    modal: EditAttachmentDescriptionModalState;
    onclose: () => void;
  } = $props();

  let loading = $state(false);
  let error = $state<string | null>(null);

  async function save(description: string) {
    loading = true;
    error = null;
    try {
      const api = serverConnectionManager.getClient(modal.serverId).getAPI(createMessageAPI);
      await api.setAttachmentDescription(
        modal.roomId,
        modal.eventId,
        modal.attachmentId,
        description
      );
      serverRegistry
        .tryGetStore(modal.serverId)
        ?.applyLocalMessageMutation(modal.roomId, modal.eventId, 'attachment-description-updated');
      onclose();
    } catch (cause) {
      error = errorMessage(cause, m('room.attachment.description_update_failed'));
    } finally {
      loading = false;
    }
  }
</script>

<AttachmentDescriptionDialog
  initialDescription={modal.description}
  {loading}
  {error}
  onsave={save}
  {onclose}
/>
