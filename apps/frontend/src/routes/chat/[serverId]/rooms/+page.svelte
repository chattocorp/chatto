<!-- @component Browse, join and create rooms on this server. -->
<script lang="ts">
  import RoomDirectory from '$lib/RoomDirectory.svelte';
  import { m } from '$lib/i18n/messages';
  import { serverIdToSegment } from '$lib/navigation';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { serverUi } from '$lib/state/server/serverUi';
  import { PaneContent, PaneHeader, PageTitle } from '$lib/ui';

  const scope = useServerScope();
  const ui = serverUi(scope.store);
  const serverSegment = serverIdToSegment(scope.serverId);
  const canCreate = $derived(
    ui.roomDirectory.roomGroups.some((group) => group.viewerCanCreateRoom)
  );
</script>

<PageTitle title={m('common.rooms')} />
<div class="pane-page">
  <PaneHeader
    title={m('common.rooms')}
    subtitle={canCreate
      ? m('room.directory.title_subtitle')
      : m('room.directory.title_subtitle_join')}
  />
  <PaneContent wide>
    <RoomDirectory
      activeCallRooms={ui.activeCallRooms}
      directory={ui.roomDirectory}
      {serverSegment}
    />
  </PaneContent>
</div>
