<!--
@component

Members section of a room: the room members, and adding or removing members
for viewers who can manage the room.
-->
<script lang="ts">
  import { m } from '$lib/i18n/messages';
  import RoomMembersPanel from '../RoomMembersPanel.svelte';
  import { useRoomManagement } from '../roomManagementContext';

  const detail = useRoomManagement();
</script>

{#key detail.roomId}
  <RoomMembersPanel
    roomId={detail.roomId}
    roomName={detail.room.name || m('common.group_conversation')}
    isUniversal={detail.room.isUniversal}
    isPrivate={detail.room.isPrivate}
    archived={detail.room.archived}
    canManageMembers={detail.canManageRoom}
    scrollRoot={detail.scrollContainer}
  />
{/key}
