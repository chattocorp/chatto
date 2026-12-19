<!--
@component

Members section of a room: the room members, and adding or removing members
for viewers who can manage the room.
-->
<script lang="ts">
  import { usesMemberNames } from '$lib/render/roomWording';
  import RoomMembersPanel from '../RoomMembersPanel.svelte';
  import { useRoomManagement } from '../roomManagementContext';

  const detail = useRoomManagement();
</script>

{#key detail.roomId}
  <RoomMembersPanel
    roomId={detail.roomId}
    roomName={detail.roomName}
    memberNames={usesMemberNames(detail.room, detail.roomName)}
    isUniversal={detail.room.isUniversal}
    isConversation={detail.room.isConversation}
    isPrivate={detail.room.isPrivate}
    archived={detail.room.archived}
    canManageMembers={detail.canManageRoom}
    scrollRoot={detail.scrollContainer}
  />
{/key}
