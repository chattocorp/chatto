<!-- @component Story-only screen around the real room directory. -->
<script lang="ts">
  import RoomDirectoryTestHarness from '$lib/RoomDirectoryTestHarness.svelte';
  import { PaneContent, PaneHeader } from '$lib/ui';
  import ScreenFrame from './ScreenFrame.svelte';
  import ScreenRoomNav from './ScreenRoomNav.svelte';
  import { roomGroups, rooms } from './fixtures';
</script>

<ScreenFrame>
  {#snippet sidebar()}<ScreenRoomNav current="rooms" />{/snippet}
  <div class="pane-page">
    <PaneHeader title="Rooms" subtitle="Find a room to join or start a new one." />
    <PaneContent wide>
      <RoomDirectoryTestHarness initialRooms={rooms} joinedRooms={rooms} {roomGroups} />
    </PaneContent>
  </div>
</ScreenFrame>
