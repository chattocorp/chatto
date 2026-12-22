<!-- @component Browse, join and create rooms on this server. -->
<script lang="ts">
  import { page } from '$app/state';
  import { afterNavigate, replaceState } from '$app/navigation';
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
  let scrollContainer = $state<HTMLDivElement>();
  let rooms: RoomDirectory;
  // SvelteKit also captures on tab hide. Replace the same entry until navigation.
  let visitId: string | undefined;
  export const snapshot = {
    capture() {
      visitId = ui.directoryVisits.save(rooms.capture(), visitId);
      return visitId;
    },
    restore(id: string) {
      visitId = id;
      rooms.restore(ui.directoryVisits.get(id));
    }
  };
  afterNavigate(({ type, from, to }) => {
    const { roomSearch, ...rest } = page.state;
    if (roomSearch) {
      replaceState('', rest);
      if (type === 'goto') {
        visitId = undefined;
        rooms.startSearch(roomSearch);
        return;
      }
    }
    if (type !== 'popstate' && from?.url.pathname === to?.url.pathname) {
      visitId = undefined;
      rooms.restore();
    }
  });
</script>

<PageTitle title={m('common.rooms')} />
<!-- Fade the new pane. Animating the shared wrapper after a modal closes
     can leave its contents inert in Chromium. -->
<div class="pane-page" data-navigation-content>
  <PaneHeader
    title={m('common.rooms')}
    subtitle={canCreate
      ? m('room.directory.title_subtitle')
      : m('room.directory.title_subtitle_join')}
  />
  <PaneContent wide bind:scrollContainer>
    <RoomDirectory
      bind:this={rooms}
      {scrollContainer}
      activeCallRooms={ui.activeCallRooms}
      directory={ui.roomDirectory}
      {serverSegment}
    />
  </PaneContent>
</div>
