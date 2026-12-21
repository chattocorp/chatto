<!-- @component Search and filter room groups, change membership and create rooms. -->
<script lang="ts">
  import { roomNameValidationError } from '@chatto/client/util/roomName';
  import IsolatedText from '$lib/i18n/IsolatedText.svelte';
  import { focusIfLost } from '$lib/utils/focusIfLost';
  import RoomDirectoryRow from './RoomDirectoryRow.svelte';
  import { getLocale } from '$lib/i18n/runtime';
  import type { ActiveCallRoomsState } from '$lib/state/server/activeCallRooms';
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { toast } from '$lib/ui/toast';
  import { m } from '$lib/i18n/messages';
  import {
    LoadingDots,
    Panel,
    ContextMenu,
    MenuItem,
    MenuSection,
    menuKeyboard,
    EmptyState,
    SegmentedControl
  } from '$lib/ui';

  import { Button, TextInput } from '$lib/ui/form';
  import type { RoomDirectoryStore, DirectoryRoom } from '$lib/state/server/roomDirectory';

  let {
    directory,
    activeCallRooms,
    serverSegment
  }: {
    directory: RoomDirectoryStore;
    activeCallRooms?: Pick<ActiveCallRoomsState, 'has'>;
    serverSegment: string;
  } = $props();

  let searchInput = $state<HTMLInputElement>();
  const searchInputId = $props.id();
  let creation = $state<{ group: { id: string; name: string }; name: string } | null>(null);
  function openCreateRoom(group: { id: string; name: string }) {
    closeGroupMenu();
    creation = { group: { id: group.id, name: group.name }, name: proposedName };
  }
  function openCreatedRoom(roomId: string, settings = false) {
    creation = null;
    const params = { serverId: serverSegment, roomId };
    void goto(
      settings
        ? resolve('/chat/[serverId]/manage/rooms/[roomId]', params)
        : resolve('/chat/[serverId]/[roomId]', params)
    );
  }
  let searchQuery = $state('');
  const proposedName = $derived(roomNameValidationError(searchQuery) ? '' : searchQuery.trim());
  /** Membership filter. Rows stay in "All" when the viewer joins or leaves them. */
  let membershipFilter = $state<'all' | 'joined' | 'not_joined'>('all');
  // --- Derived data ---

  const roomGroups = $derived(directory.roomGroups);
  const visibleRooms = $derived(directory.allRooms.filter((room) => !room.archived));

  function matchesFilters(room: DirectoryRoom): boolean {
    if (membershipFilter !== 'all') {
      const joined = directory.isJoined(room.id);
      if (joined !== (membershipFilter === 'joined')) return false;
    }
    if (!searchQuery.trim()) return true;
    const query = searchQuery.trim().toLowerCase();
    return (
      room.name.toLowerCase().includes(query) ||
      (room.description?.toLowerCase().includes(query) ?? false)
    );
  }

  const collator = $derived(new Intl.Collator(getLocale()));
  const filteredRooms = $derived(visibleRooms.filter(matchesFilters));
  function byName(a: DirectoryRoom, b: DirectoryRoom) {
    return collator.compare(a.name, b.name);
  }

  const visibleGroups = $derived.by(() => {
    const matches = new Map(filteredRooms.map((room) => [room.id, room]));
    return roomGroups
      .map((group) => ({
        group,
        rooms: group.roomIds
          .map((id) => matches.get(id))
          .filter((room) => room !== undefined)
          .sort(byName)
      }))
      .filter(
        ({ group, rooms }) =>
          rooms.length ||
          (membershipFilter !== 'joined' &&
            (group.viewerCanCreateRoom || group.viewerCanManageGroup))
      );
  });

  const creationGroups = $derived(roomGroups.filter((group) => group.viewerCanCreateRoom));
  let groupMenu = $state.raw<{ trigger: HTMLElement; anchor: DOMRect } | null>(null);

  function startCreation(event: MouseEvent) {
    const trigger = event.currentTarget as HTMLButtonElement;
    // The dialog restores the previously focused element, even on pointer activation.
    trigger.focus({ preventScroll: true });
    if (creationGroups.length === 1) return openCreateRoom(creationGroups[0]);
    groupMenu = { trigger, anchor: trigger.getBoundingClientRect() };
  }

  function closeGroupMenu() {
    const trigger = groupMenu?.trigger;
    groupMenu = null;
    trigger?.focus({ preventScroll: true });
  }

  // Watch the eligible groups once for the toolbar, panel actions and open menu.
  // Wait until removed controls have left the DOM before checking focus.
  function recoverCreationFocus(toolbar: HTMLElement) {
    const previousIds = creationGroups.map((group) => group.id);
    return () => {
      queueMicrotask(() => {
        if (!toolbar.isConnected) return;
        const trigger = groupMenu?.trigger;
        if (creationGroups.length < 2) groupMenu = null;
        if (!previousIds.some((id) => !creationGroups.some((group) => group.id === id))) return;
        focusIfLost(trigger?.isConnected ? trigger : searchInput);
      });
    };
  }

  const hasLayout = $derived(roomGroups.length > 0);
  const hasVisibleResults = $derived(
    hasLayout ? visibleGroups.length > 0 : filteredRooms.length > 0
  );

  // --- Actions ---

  async function handleJoinGroup(group: { id: string; name: string }) {
    const result = await directory.joinGroup(group.id);
    if (result.ok) {
      if (result.joinedRoomIds.length === 0) {
        toast.success(m('room.directory.already_in_group', { group: group.name }));
      } else {
        toast.success(
          result.joinedRoomIds.length === 1
            ? m('room.directory.joined_group_one', { group: group.name })
            : m('room.directory.joined_group_many', {
                count: result.joinedRoomIds.length,
                group: group.name
              })
        );
      }
    } else {
      toast.error(m('room.directory.join_group_failed'));
      console.error('Error joining group:', result.error);
    }
  }

  // A group is "join-allable" iff it has at least one not-yet-joined,
  // self-joinable room. Cheap to compute per render — no debouncing needed.
  function canJoinAllInGroup(rooms: DirectoryRoom[]): boolean {
    return rooms.some(
      (r) =>
        r.viewerCanJoinRoom &&
        !r.isUniversal &&
        !directory.isJoined(r.id) &&
        !directory.joiningIds.has(r.id)
    );
  }
</script>

{#snippet groupPanel(
  group: {
    id: string;
    name: string;
    viewerCanCreateRoom?: boolean;
    viewerCanManageGroup?: boolean;
  },
  rooms: DirectoryRoom[]
)}
  {@const joining = directory.joiningGroupIds.has(group.id)}
  {@const canJoinAll = canJoinAllInGroup(rooms)}
  {@const hintId = `${searchInputId}-create-${group.id}`}
  <Panel title={group.name} count={rooms.length} compactActions noPadding>
    {#snippet titleContent()}<bdi class="wrap-anywhere">{group.name}</bdi>{/snippet}
    {#snippet actions()}
      {#if group.viewerCanManageGroup}
        <Button
          size="compact"
          variant="secondary"
          label={m('room_list.manage_group', { group: group.name })}
          href={resolve('/chat/[serverId]/manage/room-groups/[groupId]', {
            serverId: serverSegment,
            groupId: group.id
          })}><span aria-hidden="true" class="iconify icon-[uil--setting]"></span></Button
        >
      {/if}
      {#if canJoinAll || joining}
        <Button
          variant="secondary"
          size="compact"
          loading={joining}
          disabled={joining}
          label={m('room.directory.join_all_in_group', { group: group.name })}
          onclick={() => handleJoinGroup(group)}
        >
          {#if joining}
            {m('room.directory.joining')}
          {:else}
            <span aria-hidden="true" class="iconify icon-[uil--plus]"></span>
            {m('room.directory.join_all')}
          {/if}
        </Button>
      {/if}
      {#if group.viewerCanCreateRoom}
        <Button
          variant="secondary"
          size="compact"
          label={m('room.directory.new_room_in_group', { group: group.name })}
          describedBy={rooms.length ? undefined : hintId}
          onclick={() => openCreateRoom(group)}
        >
          <span aria-hidden="true" class="iconify icon-[uil--plus]"></span>
          {m('room.directory.new_room')}
        </Button>
      {/if}
    {/snippet}
    {#if rooms.length}
      <ul class="@container selectable-list" aria-label={group.name}>
        {#each rooms as room (room.id)}
          <RoomDirectoryRow
            {room}
            {directory}
            {serverSegment}
            focusFallback={() => searchInput?.focus({ preventScroll: true })}
            activeCall={activeCallRooms?.has(room.id)}
          />
        {/each}
      </ul>
    {:else}
      <p id={hintId} class="px-4 py-3 text-sm wrap-anywhere text-muted">
        {#if proposedName && group.viewerCanCreateRoom}
          <IsolatedText
            text={m('room.directory.group_no_match_named', { name: '{name}' })}
            name={proposedName}
          />
        {:else if searchQuery.trim()}
          {m('room.directory.no_results')}
        {:else}
          {m('room.directory.group_empty')}
        {/if}
      </p>
    {/if}
  </Panel>
{/snippet}

<div {@attach recoverCreationFocus} class="mb-6 flex flex-wrap items-center gap-3">
  <div class="min-w-[min(100%,16rem)] flex-1">
    <TextInput
      bind:element={searchInput}
      id={searchInputId}
      label={m('room.directory.search_placeholder')}
      labelHidden
      leadingIcon="iconify icon-[uil--search]"
      placeholder={m('room.directory.search_placeholder')}
      bind:value={searchQuery}
    />
  </div>
  <SegmentedControl
    label={m('room.directory.filter_label')}
    options={[
      { value: 'all', label: m('room.directory.filter_all') },
      { value: 'joined', label: m('room.directory.joined') },
      { value: 'not_joined', label: m('room.directory.filter_not_joined') }
    ]}
    value={membershipFilter}
    onchange={(value) => (membershipFilter = value)}
  />
  {#if creationGroups.length}
    <Button
      size="sm"
      menuExpanded={creationGroups.length > 1 ? !!groupMenu : undefined}
      onclick={startCreation}
    >
      <span class="iconify icon-[uil--plus]" aria-hidden="true"></span>
      {m('room.directory.new_room')}
    </Button>
  {/if}
</div>

{#if groupMenu && creationGroups.length > 1}
  <ContextMenu
    anchor={groupMenu.anchor}
    presentation="floating"
    ariaLabel={m('room.directory.new_room')}
    onclose={closeGroupMenu}
  >
    <div {@attach menuKeyboard}>
      <MenuSection>
        {#each creationGroups as group (group.id)}
          <MenuItem onclick={() => openCreateRoom(group)}><bdi>{group.name}</bdi></MenuItem>
        {/each}
      </MenuSection>
    </div>
  </ContextMenu>
{/if}

{#if directory.isLoading}
  <LoadingDots class="h-24" />
{:else if !hasVisibleResults && visibleRooms.length === 0}
  <EmptyState icon="icon-[uil--comments]" title={m('room.directory.empty')} />
{:else if !hasVisibleResults && !searchQuery.trim() && membershipFilter === 'joined'}
  <EmptyState icon="icon-[uil--comments]" title={m('room.directory.empty_joined')} />
{:else if !hasVisibleResults && !searchQuery.trim() && membershipFilter === 'not_joined'}
  <EmptyState icon="icon-[uil--check-circle]" title={m('room.directory.empty_not_joined')} />
{:else if !hasVisibleResults}
  <EmptyState icon="icon-[uil--search-minus]" title={m('room.directory.no_results')} />
{:else if hasLayout}
  <div class="flex flex-col gap-6">
    {#each visibleGroups as { group, rooms } (group.id)}
      {@render groupPanel(group, rooms)}
    {/each}
  </div>
{:else}
  {@render groupPanel({ id: 'all', name: m('common.rooms') }, [...filteredRooms].sort(byName))}
{/if}

{#if creation}
  {#await import('$lib/CreateRoom.svelte') then CreateRoom}
    <CreateRoom.default
      group={creation.group}
      initialName={creation.name}
      canCreate={roomGroups.some((g) => g.id === creation?.group.id && g.viewerCanCreateRoom)}
      onclose={() => (creation = null)}
      onready={() => (searchQuery = '')}
      onopenroom={openCreatedRoom}
      onopensettings={(id) => openCreatedRoom(id, true)}
    />
  {/await}
{/if}
