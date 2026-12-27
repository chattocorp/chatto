<!-- @component Browse, join and create rooms on this server. -->
<script lang="ts">
  import { onMount } from 'svelte';
  import { page } from '$app/state';
  import { afterNavigate, onNavigate, replaceState } from '$app/navigation';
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
  let rooms = $state<RoomDirectory>();
  // Snapshot restoration can run after paint. Keep only the visit key
  // in history so Back and Forward can render the saved list from the start.
  // Shallow modal entries can omit the key without starting a new visit.
  let currentId = $state(page.state.directoryVisitId ?? crypto.randomUUID());
  const visitId = $derived(page.state.directoryVisitId ?? currentId);

  // The server scope can mount this page after the initial navigation.
  onMount(() => {
    if (!page.state.directoryVisitId)
      replaceState('', { ...page.state, directoryVisitId: currentId });
  });
  onNavigate(({ type, from, to }) => {
    if (rooms) ui.directoryVisits.save(rooms.capture(), visitId);
    if (type !== 'popstate' && from?.url.pathname === to?.url.pathname)
      currentId = crypto.randomUUID();
  });
  afterNavigate(({ type }) => {
    currentId = visitId;
    const { roomSearch, ...rest } = page.state;
    if (!rest.directoryVisitId || roomSearch) {
      replaceState('', { ...rest, directoryVisitId: visitId });
    }
    if (roomSearch && type === 'goto') rooms?.startSearch(roomSearch);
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
  {#key visitId}
    <PaneContent wide bind:scrollContainer>
      <RoomDirectory
        scopedRoles={scope.store.serverInfo?.supportsScopedRoleAssignments}
        bind:this={rooms}
        visit={ui.directoryVisits.get(visitId)}
        {scrollContainer}
        activeCallRooms={ui.activeCallRooms}
        directory={ui.roomDirectory}
        {serverSegment}
      />
    </PaneContent>
  {/key}
</div>
