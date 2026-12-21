<!--
@component

The server Overview: the server's identity, its welcome message and message of
the day, a setup reminder for administrators, current activity, rooms to join,
and the server's Neighbors. Every section except the identity and the room
preview hides itself when it has nothing to show.
-->
<script lang="ts">
  import ServerOverviewActivity, {
    type OverviewCall
  } from '$lib/components/overview/ServerOverviewActivity.svelte';
  import ServerOverviewDirectMessages from '$lib/components/overview/ServerOverviewDirectMessages.svelte';
  import ServerOverviewHeader from '$lib/components/overview/ServerOverviewHeader.svelte';
  import ServerOverviewNeighbors from '$lib/components/overview/ServerOverviewNeighbors.svelte';
  import ServerOverviewSetup from '$lib/components/overview/ServerOverviewSetup.svelte';
  import ServerOverviewWelcome from '$lib/components/overview/ServerOverviewWelcome.svelte';
  import MarkdownContent from '$lib/components/MarkdownContent.svelte';
  import { m } from '$lib/i18n/messages';
  import { serverIdToSegment } from '$lib/navigation';
  import { openRoomNotification } from '$lib/notifications/openRoomNotification';
  import ServerOverviewRooms from '$lib/components/overview/ServerOverviewRooms.svelte';
  import { catchUpRooms, missingProfileItems, recentDirectMessages } from '$lib/serverOverview';
  import { getAppUiState } from '$lib/state/appUi.svelte';
  import { openAndJoinRoomCall } from '$lib/navigation/joinRoomCall';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { serverUi } from '$lib/state/server/serverUi';
  import { PaneContent, PaneHeader, PageTitle, Panel } from '$lib/ui';
  import { getLiveDisplayName } from '$lib/state/userProfiles.svelte';
  import { RoomKind } from '@chatto/client/api/roomDirectory';
  import { roomListName, roomNameById } from '$lib/render/roomName';
  import type { NotificationAttentionLevel } from '@chatto/client/api/notifications';

  // Re-derives reactively when the URL `[serverId]` changes. Directory rows
  // and membership are selected directly from that server's projection.
  const serverScope = useServerScope();
  const appUi = getAppUiState();

  const stores = serverScope.store;
  const ui = serverUi(stores);
  const serverSegment = $derived(serverIdToSegment(serverScope.serverId));
  /** Origin of the current server. It hosts the cached Neighbor profile images. */
  const serverOrigin = new URL(serverScope.connection.connectBaseUrl).origin;

  const profile = $derived(stores.projection.server);
  const missingProfile = $derived(
    profile && stores.permissions.canManageServer ? missingProfileItems(profile) : []
  );

  const calls = $derived.by((): OverviewCall[] => {
    const { navigation, activeCallRooms } = ui;
    return stores.projection.activeCalls.flatMap((call) => {
      const roomId = call.room?.id;
      if (!roomId || !navigation.isRoomMember(roomId)) return [];
      const participants = activeCallRooms.getParticipants(roomId);
      if (participants.length === 0) return [];
      return [
        { roomId, roomName: roomNameById(navigation, roomId, call.room?.name), participants }
      ];
    });
  });

  const catchUp = $derived.by(() => {
    const { navigation, roomUnread } = ui;
    return catchUpRooms(
      navigation.rooms,
      (roomId) => roomUnread.roomIsUnread(roomId),
      (room) => roomListName(room, navigation.currentUserId)
    );
  });

  const directMessages = $derived(recentDirectMessages(ui.navigation.rooms));

  const motd = $derived(stores.projection.serverState?.motd?.trim() || null);
  /** The side column shows only when it has content; otherwise the main column takes the width. */
  const hasAside = $derived(
    !!motd || calls.length > 0 || catchUp.length > 0 || directMessages.length > 0
  );

  function openNotification(roomId: string, attentionLevel: NotificationAttentionLevel) {
    const isDM = ui.navigation.rooms.some(
      (room) => room.id === roomId && room.type === RoomKind.DM
    );
    void openRoomNotification(serverScope, appUi, roomId, { isDM, attentionLevel });
  }

  /** Open the room with its call panel, where the viewer joins the call. */
  function joinCall(roomId: string) {
    void openAndJoinRoomCall(serverScope, appUi, roomId);
  }
</script>

<PageTitle title={m('chat.overview.title')} />

<div class="pane-page">
  <PaneHeader title={m('chat.overview.title')} />

  <PaneContent wide>
    <div class="@container flex flex-col gap-8">
      {#if profile}
        <ServerOverviewHeader
          name={profile.name}
          logoUrl={profile.logoUrl}
          bannerUrl={profile.bannerUrl}
          description={profile.description}
        />
      {/if}

      <ServerOverviewSetup
        serverId={serverScope.serverId}
        {serverSegment}
        missing={missingProfile}
      />

      <!--
        Wide containers: the welcome message and rooms on the left, the side column
        on the right. The side column spans both rows, and the second row takes
        the extra height, so a tall side column does not open a gap below the
        welcome message. Narrow containers stack welcome, side column, and rooms.
      -->
      <div
        class={[
          'grid gap-8',
          hasAside &&
            '@min-[54rem]:grid-cols-[minmax(0,1fr)_22rem] @min-[54rem]:grid-rows-[auto_1fr]'
        ]}
      >
        <div class="min-w-0 empty:hidden @min-[54rem]:col-start-1 @min-[54rem]:row-start-1">
          <ServerOverviewWelcome welcomeMessage={profile?.welcomeMessage} />
        </div>

        {#if hasAside}
          <aside
            class="flex min-w-0 flex-col gap-6 @min-[54rem]:col-start-2 @min-[54rem]:row-span-2 @min-[54rem]:row-start-1"
          >
            {#if motd}
              <Panel title={m('common.message_of_the_day')}>
                <MarkdownContent source={motd} />
              </Panel>
            {/if}
            <ServerOverviewActivity
              {serverSegment}
              {calls}
              {catchUp}
              onjoincall={joinCall}
              onopennotification={openNotification}
            />
            <ServerOverviewDirectMessages
              conversations={directMessages}
              viewerId={stores.projectionViewerId}
              serverId={serverScope.serverId}
              isUnread={(roomId) => ui.roomUnread.roomIsUnread(roomId)}
              getDisplayName={getLiveDisplayName}
              onopennotification={openNotification}
            />
          </aside>
        {/if}

        <!-- Let the compact preview title share a line with the link when both fit. -->
        <div
          class="min-w-0 @min-[54rem]:col-start-1 @min-[54rem]:row-start-2 max-md:[&_.panel-header]:gap-x-1 max-md:[&_.panel-header>div:first-child]:basis-auto"
        >
          {#key ui.roomDirectory}
            <ServerOverviewRooms
              directory={ui.roomDirectory}
              activeCallRooms={ui.activeCallRooms}
              {serverSegment}
            />
          {/key}
        </div>
      </div>

      <ServerOverviewNeighbors {serverOrigin} />
    </div>
  </PaneContent>
</div>
