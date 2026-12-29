<!--
@component

Shared frame of the room management sections. It loads the room, follows the
realtime events that change or remove it, renders the header and the section
tabs, and provides the room to the General, Members, and Permissions pages
through `roomManagementContext`.
-->
<script lang="ts">
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { createSessionGuard } from '$lib/state/server/sessionGuard.svelte';
  import { onDestroy, type Snippet } from 'svelte';
  import { page } from '$app/state';
  import { resolve } from '$app/paths';
  import { serverIdToSegment } from '$lib/navigation';
  import { createAdminRoomLayoutAPI } from '$lib/api/adminRoomLayout';
  import { useProjectionEvent } from '$lib/hooks';
  import { Button } from '$lib/ui/form';
  import {
    AccessDenied,
    EmptyState,
    LoadingDots,
    PaneContent,
    PaneHeader,
    PageTitle,
    TabNav,
    type TabNavItem
  } from '$lib/ui';
  import { classifyManagementLoadError } from '$lib/utils/managementLoadError';
  import { adminQueryKeys } from '$lib/query/admin';
  import { createQuery } from '$lib/query/client';
  import {
    invalidateAdminRoomLayoutQueries,
    purgeAdminRoomQuery
  } from '$lib/query/adminInvalidation';
  import { invalidateRoomMemberQueries } from '$lib/query/roomMembers';
  import RoomName from '$lib/components/chat/RoomName.svelte';
  import { roomListName } from '$lib/render/roomName';
  import { RoomFormat, RoomKind } from '@chatto/api-types/api/v1/rooms_pb';
  import { roleAssignmentAccess } from '$lib/query/roleAssignments.svelte';
  import { m } from '$lib/i18n/messages';
  import { provideRoomManagement, type RoomMutationScope } from './roomManagementContext';

  let { children }: { children: Snippet } = $props();

  const serverScope = useServerScope();

  const roomId = $derived(page.params.roomId!);
  const isPermissionsSection = $derived(
    page.route.id === '/chat/[serverId]/manage/rooms/[roomId]/permissions'
  );
  const activeServerId = serverScope.serverId;
  const serverSegment = serverIdToSegment(activeServerId);

  let scrollContainer = $state<HTMLDivElement>();
  const session = createSessionGuard(serverScope);
  /** Increases when the room snapshot changes, so an older save does not overwrite it. */
  let snapshotGeneration = 0;
  let pendingMemberRevalidation: { roomId: string } | null = null;

  onDestroy(() => {
    pendingMemberRevalidation = null;
  });

  const roomQuery = createQuery(() => {
    const connection = serverScope.connection;
    const targetRoomId = roomId;
    return {
      queryKey: adminQueryKeys.room(serverScope, targetRoomId),
      queryFn: async ({ signal }) => {
        const revalidation = pendingMemberRevalidation;
        const room = await connection
          .getAPI(createAdminRoomLayoutAPI)
          .getRoom(targetRoomId, { signal });
        if (
          !signal.aborted &&
          room &&
          revalidation !== null &&
          pendingMemberRevalidation === revalidation &&
          revalidation.roomId === targetRoomId
        ) {
          pendingMemberRevalidation = null;
          void invalidateRoomMemberQueries(serverScope, targetRoomId);
        }
        return room;
      },
      refetchOnMount: 'always' as const
    };
  });

  const room = $derived(roomQuery.data ?? null);
  const canManageRoom = $derived(room?.canManageRoom ?? false);
  const canManagePermissions = $derived(room?.canManagePermissions ?? false);
  const backHref = $derived(
    serverScope.store.permissions.canManageRooms
      ? resolve('/chat/[serverId]/manage/rooms', { serverId: serverSegment })
      : resolve('/chat/[serverId]/[roomId]', { serverId: serverSegment, roomId })
  );
  const loading = $derived(roomQuery.isPending);
  const classifiedLoadError = $derived(
    roomQuery.error ? classifyManagementLoadError(roomQuery.error) : null
  );
  const accessDenied = $derived(
    classifiedLoadError?.kind === 'access-denied' || (!loading && !room)
  );
  const loadFailure = $derived(
    classifiedLoadError?.kind === 'failure' ? classifiedLoadError.message : null
  );

  function isCurrentRoom(target: RoomMutationScope | undefined): target is RoomMutationScope {
    return session.isCurrent(target) && target.roomId === roomId;
  }

  provideRoomManagement({
    get roomId() {
      return roomId;
    },
    get room() {
      return room!;
    },
    get roomName() {
      return roomName;
    },
    get canManageRoom() {
      return canManageRoom;
    },
    get scrollContainer() {
      return scrollContainer;
    },
    mutationScope() {
      return { ...session.snapshot(), roomId, snapshotGeneration };
    },
    isCurrentRoom,
    canApplyRoomSnapshot(target) {
      return isCurrentRoom(target) && target.snapshotGeneration === snapshotGeneration;
    }
  });

  useProjectionEvent((event) => {
    if (event.resource?.case === 'rooms') {
      if (
        !event.replaceResource &&
        !event.removedRoomIds.includes(roomId) &&
        !event.resource.value.rooms.some((room) => room.room?.id === roomId)
      )
        return;
      if (event.resource.value.rooms.some((room) => room.room?.id === roomId)) {
        snapshotGeneration += 1;
        invalidateAdminRoomLayoutQueries(serverScope, roomId);
        return;
      }
      snapshotGeneration += 1;
      session.invalidate();
      purgeAdminRoomQuery(serverScope, roomId);
      return;
    }
    if (event.event?.event.case === 'roomDeleted' && event.event.event.value.roomId === roomId) {
      snapshotGeneration += 1;
      session.invalidate();
      pendingMemberRevalidation = { roomId };
      purgeAdminRoomQuery(serverScope, roomId);
      return;
    }
  });

  const rolesSection = $derived(page.route.id === '/chat/[serverId]/manage/rooms/[roomId]/roles');
  const listed = $derived(serverScope.store.roomList?.rooms.find((entry) => entry.id === roomId));
  const supported = $derived(
    serverScope.store.serverInfo?.supportsScopedRoleAssignments &&
      !room?.isConversation &&
      !listed?.isConversation &&
      listed?.type !== RoomKind.DM
  );
  const inspect = $derived(supported && serverScope.store.permissions.canAdminManageRoles);
  // A direct link can be outside the visible directory. Probe only that case.
  const access = roleAssignmentAccess(serverScope, () =>
    supported && !rolesSection && !listed && !loading && !inspect ? { tier: 'room', roomId } : null
  );
  const canOpenRoles = $derived(
    supported && (rolesSection || inspect || listed?.viewerCanAssignRoles || access.isSuccess)
  );
  const sectionTabs = $derived.by<TabNavItem[]>(() => {
    if (!room) return [];
    const params = { serverId: serverSegment, roomId };
    const routeId = page.route.id;
    const base = '/chat/[serverId]/manage/rooms/[roomId]';
    const items: TabNavItem[] = [];
    if (canManageRoom) {
      items.push({
        href: resolve('/chat/[serverId]/manage/rooms/[roomId]', params),
        label: m('admin.rooms_admin.tabs.general'),
        icon: 'icon-[uil--sliders-v-alt]',
        current: routeId === base
      });
    }
    items.push(
      {
        href: resolve('/chat/[serverId]/manage/rooms/[roomId]/members', params),
        label: m('admin.rooms_admin.tabs.members'),
        icon: 'icon-[uil--users-alt]',
        current: routeId === `${base}/members`
      },
      {
        href: resolve('/chat/[serverId]/manage/rooms/[roomId]/permissions', params),
        label: m('admin.rooms_admin.tabs.permissions'),
        icon: 'icon-[uil--shield-check]',
        current: isPermissionsSection
      }
    );
    if (canOpenRoles)
      items.push({
        href: resolve('/chat/[serverId]/manage/rooms/[roomId]/roles', params),
        label: m('chat.management_nav.roles'),
        icon: 'icon-[uil--users-alt]',
        current: rolesSection
      });
    return items;
  });

  const roomName = $derived.by(() => {
    if (room?.name) return room.name;
    if (room?.isConversation) {
      if (listed) return roomListName(listed, serverScope.store.projectionViewerId);
    }
    return m('common.group_conversation');
  });
  const isCallRoom = $derived(room?.format === RoomFormat.CALL);
  const roomTitle = $derived(room ? `${isCallRoom || room.isPrivate ? '' : '#'}${roomName}` : null);
  const settingsTitle = $derived(
    m(room?.isConversation ? 'room.conversation.settings' : 'room_list.room_settings')
  );
  const pageTitle = $derived(roomTitle ? `${roomTitle} · ${settingsTitle}` : settingsTitle);
</script>

<PageTitle title={m('admin.common.server_admin_page_title', { title: pageTitle })} />

{#if !loading && !loadFailure && !rolesSection && !room && canOpenRoles && page.route.id === '/chat/[serverId]/manage/rooms/[roomId]'}
  <div class="pane-page">
    <PaneHeader title={listed?.name || roomId} {backHref} /><PaneContent>
      <Button
        href={resolve('/chat/[serverId]/manage/rooms/[roomId]/roles', {
          serverId: serverSegment,
          roomId
        })}>{m('chat.management_nav.roles')}</Button
      >
    </PaneContent>
  </div>
{:else if !rolesSection && !loading && loadFailure}
  <EmptyState icon="icon-[uil--exclamation-triangle]" title={m('common.error.generic')}>
    <div class="flex flex-col items-center gap-4">
      <p>{loadFailure}</p>
      <Button variant="secondary" onclick={() => void roomQuery.refetch()}>
        {m('common.retry')}
      </Button>
    </div>
  </EmptyState>
{:else if (rolesSection && !supported) || (!rolesSection && !loading && (accessDenied || !room || !canManagePermissions))}
  <AccessDenied
    message={m('ui.access_denied.message')}
    backHref={resolve('/chat/[serverId]', { serverId: serverSegment })}
    backLabel={m('chat.management_nav.back_to_server')}
  />
{:else}
  <div class="pane-page">
    {#snippet roomTitleContent()}
      {#if room}<RoomName {...room} name={roomName} truncate />{/if}
    {/snippet}
    <PaneHeader
      title={roomTitle ?? (rolesSection ? listed?.name || roomId : settingsTitle)}
      titleContent={isCallRoom ? roomTitleContent : undefined}
      subtitle={settingsTitle}
      {backHref}
    >
      {#snippet tabs()}
        <TabNav
          label={room?.isConversation ? settingsTitle : m('admin.rooms_admin.tabs.label')}
          items={sectionTabs}
        />
      {/snippet}
    </PaneHeader>

    <PaneContent bind:scrollContainer fillHeight={isPermissionsSection}>
      <div class={['flex flex-col gap-6', isPermissionsSection && 'min-h-0 flex-1']}>
        {#if rolesSection || room}
          {@render children()}
        {:else}
          <LoadingDots class="h-40 w-full" />
        {/if}
      </div>
    </PaneContent>
  </div>
{/if}
