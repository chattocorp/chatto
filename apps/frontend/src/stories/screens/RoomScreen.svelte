<!-- @component Story-only screen around the real room page: timeline, composer, and members. -->
<script lang="ts">
  import { onDestroy } from 'svelte';
  import ServerScopeProvider from '$lib/state/servers/ServerScopeProvider.svelte';
  import { AppUiState, provideAppUiState } from '$lib/state/appUi.svelte';
  import Room from '../../routes/chat/[serverId]/[roomId]/Room.svelte';
  import ScreenFrame from './ScreenFrame.svelte';
  import ScreenRoomNav from './ScreenRoomNav.svelte';
  import { createRoomServer } from './roomServer';

  const { roomId, scope, dispose } = createRoomServer();
  onDestroy(dispose);

  // The root layout does this for the current route. It also opens the member list.
  const appUi = provideAppUiState(new AppUiState(() => scope.store.loadRoomMembers(roomId)));
  appUi.setActiveRoomScope(scope.serverId, roomId);
  appUi.loadVisibleRoomMembers();
</script>

<ScreenFrame>
  {#snippet sidebar()}<ScreenRoomNav current={roomId} />{/snippet}
  <ServerScopeProvider {...scope}><Room {roomId} /></ServerScopeProvider>
</ScreenFrame>
