<script lang="ts">
  import { usesMemberNames } from '$lib/render/roomWording';
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import type { LeaveRoomModalState } from '$lib/modal';
  import { serverIdToSegment } from '$lib/navigation';
  import { createRoomCommandAPI } from '@chatto/client/api/rooms';
  import { serverConnectionManager, serverRegistry } from '$lib/client';
  import { clearLastRoom } from '$lib/storage/lastRoom';
  import { toast } from '$lib/ui/toast';
  import { m } from '$lib/i18n/messages';
  import LeaveRoomDialog from '$lib/components/chat/LeaveRoomDialog.svelte';

  let {
    modal,
    onclose
  }: {
    modal: LeaveRoomModalState;
    onclose: () => void;
  } = $props();

  let leaving = $state(false);
  const room = $derived(
    serverRegistry
      .tryGetStore(modal.serverId)
      ?.roomList.rooms.find((room) => room.id === modal.roomId)
  );

  async function leaveRoom() {
    leaving = true;
    try {
      const api = serverConnectionManager.getClient(modal.serverId).getAPI(createRoomCommandAPI);
      await api.leaveRoom(modal.roomId);
    } catch (error) {
      toast.error(m(room?.isConversation ? 'room.conversation.leave_failed' : 'room.leave.failed'));
      console.error('Error leaving room:', error);
      onclose();
      return;
    } finally {
      leaving = false;
    }

    clearLastRoom(modal.serverId);
    goto(resolve('/chat/[serverId]', { serverId: serverIdToSegment(modal.serverId) }));
  }
</script>

<LeaveRoomDialog
  name={modal.roomName}
  isConversation={room?.isConversation}
  usesMemberNames={usesMemberNames(room, modal.roomName)}
  canRejoin={room?.viewerCanRejoin}
  loading={leaving}
  onconfirm={leaveRoom}
  {onclose}
/>
