<!-- @component Search and filter room groups, change membership and create rooms. -->
<script lang="ts">
  import { onDestroy, tick } from 'svelte';
  import { SvelteSet } from 'svelte/reactivity';
  import {
    roomQuery,
    searchName,
    createRoomIndex,
    matchRoom,
    directoryCandidates
  } from './roomSearch';
  import type { DirectoryVisit } from './state/server/roomDirectory';
  import { canonicalRoomName, roomNameValidationError } from '@chatto/client/util/roomName';
  import IsolatedText from '$lib/i18n/IsolatedText.svelte';
  import { shouldAutoFocus } from '$lib/utils/shouldAutoFocus';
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
    IconButton,
    ConfirmDialog,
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
    scopedRoles = false,
    serverSegment,
    visit,
    scrollContainer
  }: {
    directory: RoomDirectoryStore;
    scopedRoles?: boolean;
    activeCallRooms?: Pick<ActiveCallRoomsState, 'has'>;
    serverSegment: string;
    visit?: DirectoryVisit;
    scrollContainer?: HTMLDivElement;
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
  let searchQuery = $derived(visit?.text ?? '');
  let membershipFilter = $derived<DirectoryVisit['filter']>(visit?.filter ?? 'all');
  const held = $derived(new SvelteSet(visit?.heldIds));
  const query = $derived(roomQuery(searchQuery));
  const proposedName = $derived.by(() => {
    const name = searchName(searchQuery);
    return query && !roomNameValidationError(name) ? name : '';
  });
  const roomGroups = $derived(directory.roomGroups);
  const hasLayout = $derived(roomGroups.length > 0);
  const collator = $derived(new Intl.Collator(getLocale()));
  const candidates = $derived(directoryCandidates(directory.allRooms, roomGroups));
  function included(room: DirectoryRoom) {
    return (
      membershipFilter === 'all' ||
      held.has(room.id) ||
      directory.isJoined(room.id) === (membershipFilter === 'joined')
    );
  }
  function byName(a: DirectoryRoom, b: DirectoryRoom) {
    return collator.compare(a.name, b.name);
  }
  const publicNames = $derived(
    new Set(
      candidates
        .filter(({ room }) => !room.isPrivate)
        .map(({ room }) => canonicalRoomName(room.name))
    )
  );
  const creationGroups = $derived(roomGroups.filter((group) => group.viewerCanCreateRoom));
  const canPropose = $derived(
    proposedName &&
      membershipFilter !== 'joined' &&
      creationGroups.length &&
      !publicNames.has(canonicalRoomName(proposedName))
  );

  const indexRooms = createRoomIndex();
  const indexed = $derived(indexRooms(candidates));
  const matches = $derived.by(() => {
    const q = query;
    if (!q) return [];
    return indexed
      .flatMap(({ room, order, name, group, description }) => {
        const result = matchRoom(q, name, group, description);
        return result ? [{ room, order, result }] : [];
      })
      .sort(
        (a, b) =>
          a.result.rank - b.result.rank ||
          byName(a.room, b.room) ||
          a.order - b.order ||
          a.room.id.localeCompare(b.room.id)
      );
  });
  const results = $derived(matches.filter(({ room }) => included(room)));
  const emptyTitle = $derived.by(() => {
    const args = { query: searchQuery.trim() };
    if (matches.length && membershipFilter === 'joined')
      return m('room.directory.no_match_joined', args);
    if (matches.length && membershipFilter === 'not_joined')
      return m('room.directory.no_match_not_joined', args);
    return m('room.directory.no_match', args);
  });
  const filteredRooms = $derived(candidates.map(({ room }) => room).filter(included));
  const visibleGroups = $derived.by(() => {
    const roomsById = new Map(filteredRooms.map((room) => [room.id, room]));
    return roomGroups
      .map((group) => ({
        group,
        rooms: group.roomIds
          .map((id) => roomsById.get(id))
          .filter((room) => room !== undefined)
          .sort(byName)
      }))
      .filter(
        ({ group, rooms }) =>
          rooms.length ||
          (membershipFilter !== 'joined' &&
            (group.viewerCanCreateRoom ||
              group.viewerCanManageGroup ||
              (scopedRoles && group.viewerCanAssignRoles)))
      );
  });
  // A removed row may already have lost DOM focus when Svelte tears it down.
  let focusedResult: HTMLElement | null = null;
  function releaseResultFocus() {
    const row = focusedResult;
    // A DOM removal can fire focusout before the row is detached.
    queueMicrotask(() => {
      if (row?.isConnected && row === focusedResult && !row.contains(document.activeElement))
        focusedResult = null;
    });
  }
  function recoverResultFocus(toolbar: HTMLElement) {
    const rows = results;
    return () => {
      const row = focusedResult;
      if (!row || !rows.length) return;
      queueMicrotask(() => {
        if (!row.isConnected && focusedResult === row) {
          focusedResult = null;
          if (toolbar.isConnected) focusIfLost(searchInput);
        }
      });
    };
  }
  let announcement = $state('');
  let timer: ReturnType<typeof setTimeout>;
  onDestroy(() => clearTimeout(timer));
  function changeSearch(text: string, filter = membershipFilter) {
    pending = undefined;
    searchQuery = text;
    membershipFilter = filter;
    held.clear();
    if (scrollContainer) scrollContainer.scrollTop = 0;
    clearTimeout(timer);
    announcement = '';
    if (query)
      timer = setTimeout(() => {
        if (!directory.isLoading)
          announcement = results.length
            ? m('room.directory.results_count', { count: results.length })
            : emptyTitle;
      }, 500);
  }
  function clearSearch() {
    changeSearch('');
    searchInput?.focus();
  }
  let pending = $derived(visit);
  export function capture(): DirectoryVisit {
    const row = document.activeElement?.closest<HTMLElement>('[data-directory-room]');
    return {
      text: searchQuery,
      filter: membershipFilter,
      heldIds: [...held],
      top: scrollContainer?.scrollTop ?? 0,
      roomId: row?.dataset.directoryRoom
    };
  }
  export function startSearch(text: string) {
    changeSearch(text);
    if (shouldAutoFocus()) searchInput?.focus({ preventScroll: true });
  }
  function restorePosition(toolbar: HTMLElement) {
    const visit = pending;
    const container = scrollContainer;
    if (!visit || !container || directory.isLoading) return;
    // Wait for the DOM bindings, without yielding a frame to Svelte's async tick.
    queueMicrotask(() => {
      if (!toolbar.isConnected || pending !== visit) return;
      pending = undefined;
      container.scrollTop = visit.top;
      if (visit.roomId) {
        const restored = container.querySelector<HTMLAnchorElement>(
          `[data-directory-room="${CSS.escape(visit.roomId)}"] a`
        );
        focusIfLost(restored ?? searchInput);
      }
    });
  }
  let namedButton = $state<HTMLButtonElement | HTMLAnchorElement>();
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

  const hasVisibleResults = $derived(
    hasLayout ? visibleGroups.length > 0 : filteredRooms.length > 0
  );
  let confirming = $state.raw<{ id: string; trigger: HTMLElement } | null>(null);
  // reactive-escape-hatch: close the modal permanently if a live update removes its last target.
  $effect(() => {
    if (!confirming) return;
    const id = confirming.id;
    const panel = visibleGroups.find(({ group }) => group.id === id);
    if (!panel || !joinable(panel.rooms).length) confirming = null;
  });
  function joinable(rooms: DirectoryRoom[]) {
    return rooms.filter(
      (r) =>
        r.viewerCanJoinRoom &&
        !r.viewerInvitation &&
        !r.isUniversal &&
        !directory.isJoined(r.id) &&
        !directory.joiningIds.has(r.id)
    );
  }
  async function handleJoinGroup(
    group: { id: string; name: string },
    rooms: DirectoryRoom[],
    trigger: HTMLElement
  ) {
    const list = trigger.closest('[data-panel]')?.querySelector('ul');
    const restoreFocus = document.activeElement === trigger || confirming?.trigger === trigger;
    confirming = null;
    for (const room of rooms) held.add(room.id);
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
      toast.error(m('room.directory.join_group_partial', { group: group.name }));
    }
    await tick();
    if (restoreFocus)
      focusIfLost(trigger.isConnected ? trigger : (list?.querySelector('a') ?? undefined));
  }
</script>

{#snippet groupPanel(
  group: {
    id: string;
    name: string;
    viewerCanCreateRoom?: boolean;
    viewerCanManageGroup?: boolean;
    viewerCanAssignRoles?: boolean;
  },
  rooms: DirectoryRoom[]
)}
  {@const joining = directory.joiningGroupIds.has(group.id)}
  {@const eligible = joinable(rooms)}
  {@const hintId = `${searchInputId}-create-${group.id}`}
  <Panel title={group.name} count={rooms.length} compactActions layout="flush">
    {#snippet titleContent()}<bdi class="wrap-anywhere">{group.name}</bdi>{/snippet}
    {#snippet actions()}
      {#if group.viewerCanManageGroup}
        {@const label = `${m('room_list.open_group_settings')}: ${group.name}`}
        <Button
          size="compact"
          variant="secondary"
          {label}
          title={label}
          href={resolve('/chat/[serverId]/manage/room-groups/[groupId]', {
            serverId: serverSegment,
            groupId: group.id
          })}><span aria-hidden="true" class="iconify icon-[uil--setting]"></span></Button
        >
      {:else if scopedRoles && group.viewerCanAssignRoles}
        <Button
          size="compact"
          variant="secondary"
          href={resolve('/chat/[serverId]/manage/room-groups/[groupId]/roles', {
            serverId: serverSegment,
            groupId: group.id
          })}>{m('chat.management_nav.roles')}</Button
        >
      {/if}
      {#if hasLayout && membershipFilter !== 'joined' && (eligible.length >= 2 || joining)}
        <Button
          variant="secondary"
          size="compact"
          loading={joining}
          disabled={joining}
          label={joining
            ? m('room.directory.joining')
            : m('room.directory.join_all_in_group_count', {
                group: group.name,
                count: eligible.length
              })}
          onclick={(event) => {
            const trigger = event.currentTarget as HTMLElement;
            if (eligible.length > 5) {
              trigger.focus({ preventScroll: true });
              confirming = { id: group.id, trigger };
            } else void handleJoinGroup(group, eligible, trigger);
          }}
        >
          {#if joining}
            {m('room.directory.joining')}
          {:else}
            <span aria-hidden="true" class="iconify icon-[uil--plus]"></span>
            {m('room.directory.join_all_count', { count: eligible.length })}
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
      <ul
        class="@container selectable-list [&>li]:[content-visibility:auto]"
        aria-label={group.name}
      >
        {#each rooms as room (room.id)}
          <RoomDirectoryRow
            {room}
            onjoin={() => held.add(room.id)}
            onleave={() => held.add(room.id)}
            {directory}
            {serverSegment}
            focusFallback={() => searchInput?.focus({ preventScroll: true })}
            activeCall={activeCallRooms?.has(room.id)}
          />
        {/each}
      </ul>
    {:else}
      <p id={hintId} class="px-4 py-3 text-sm wrap-anywhere text-muted">
        {m('room.directory.group_empty')}
      </p>
    {/if}
  </Panel>
  {#if confirming?.id === group.id && eligible.length}
    {@const trigger = confirming.trigger}
    <ConfirmDialog
      tone="info"
      title={m('room.directory.join_all_title_count', { count: eligible.length })}
      actionLabel={m('room.directory.join_all_action_count', { count: eligible.length })}
      actionIcon="iconify icon-[uil--plus]"
      onclose={() => (confirming = null)}
      onconfirm={() => handleJoinGroup(group, eligible, trigger)}
    >
      {m('room.directory.join_all_body', { group: group.name })}
    </ConfirmDialog>
  {/if}
{/snippet}

<div class="sr-only" role="status">{announcement}</div>
<div
  {@attach recoverResultFocus}
  {@attach restorePosition}
  {@attach recoverCreationFocus}
  class="mb-6 list-toolbar"
>
  <TextInput
    bind:element={searchInput}
    id={searchInputId}
    label={m('room.directory.search_placeholder')}
    labelHidden
    leadingIcon="iconify icon-[uil--search]"
    placeholder={m('room.directory.search_placeholder')}
    value={searchQuery}
    oninput={(event) => changeSearch((event.target as HTMLInputElement).value)}
    onkeydown={(event) => {
      if (event.key === 'Escape' && searchQuery) {
        event.stopPropagation();
        clearSearch();
      }
    }}
  >
    {#snippet trailing()}{#if searchQuery}<IconButton
          size="sm"
          label={m('room.directory.clear_search')}
          icon="icon-[uil--times]"
          onclick={clearSearch}
        />{/if}{/snippet}
  </TextInput>
  <SegmentedControl
    label={m('room.directory.filter_label')}
    options={[
      { value: 'all', label: m('room.directory.filter_all') },
      { value: 'joined', label: m('room.directory.joined') },
      { value: 'not_joined', label: m('room.directory.filter_not_joined') }
    ]}
    value={membershipFilter}
    onchange={(value) => changeSearch(searchQuery, value)}
  />
  {#if creationGroups.length}
    <Button
      size="sm"
      menuExpanded={creationGroups.length > 1
        ? !!groupMenu && groupMenu.trigger !== namedButton
        : undefined}
      onclick={startCreation}
    >
      <span class="iconify icon-[uil--plus]" aria-hidden="true"></span>
      {m('room.directory.new_room')}
    </Button>
  {/if}
</div>

{#if groupMenu && creationGroups.length > 1}
  <ContextMenu
    scrollDismissal="all"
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

{#snippet proposal()}
  <div
    class="flex max-w-full flex-wrap items-center justify-center gap-2 text-sm text-muted [&_.button-content]:min-w-0 [&_button]:max-w-full"
  >
    {#if results.length}{m('room.directory.nothing_suitable')}{/if}
    <Button
      variant="secondary"
      size="compact"
      menuExpanded={creationGroups.length > 1
        ? !!groupMenu && groupMenu.trigger === namedButton
        : undefined}
      bind:element={namedButton}
      onclick={startCreation}
    >
      <span class="max-w-full truncate"
        ><IsolatedText
          text={m('room.directory.new_room_named', { name: '{name}' })}
          name={proposedName}
        /></span
      >
    </Button>
  </div>
{/snippet}

{#if directory.isLoading}
  <LoadingDots class="h-24" />
{:else if query}
  {#if results.length}
    <Panel title={m('room.directory.results')} count={results.length} layout="flush">
      <ul
        class="@container selectable-list [&>li]:[content-visibility:auto]"
        aria-label={m('room.directory.results')}
        onfocusout={releaseResultFocus}
        onfocusin={(event) =>
          (focusedResult = (event.target as Element).closest<HTMLElement>('[data-directory-room]'))}
      >
        {#each results as { room, result } (room.id)}
          <RoomDirectoryRow
            {room}
            {result}
            {directory}
            {serverSegment}
            activeCall={activeCallRooms?.has(room.id)}
            onjoin={() => held.add(room.id)}
            onleave={() => held.add(room.id)}
            focusFallback={() => searchInput?.focus({ preventScroll: true })}
          />
        {/each}
      </ul>
    </Panel>
    {#if canPropose}<div class="mt-4">{@render proposal()}</div>{/if}
  {:else}
    <div class="wrap-anywhere">
      <EmptyState icon="icon-[uil--search-minus]" title={emptyTitle}>
        <!-- Let the wrapping title set the width, even for long proposed names. -->
        <div class="flex w-full flex-col items-center gap-1 [contain:inline-size]">
          {#if matches.length}
            <Button
              size="sm"
              variant="secondary"
              onclick={() => {
                changeSearch(searchQuery, 'all');
                searchInput?.focus();
              }}>{m('room.directory.search_all')}</Button
            >
          {/if}
          {#if canPropose}{@render proposal()}{/if}
        </div>
      </EmptyState>
    </div>
  {/if}
{:else if !hasVisibleResults && !candidates.length}
  <EmptyState icon="icon-[uil--comments]" title={m('room.directory.empty')} />
{:else if !hasVisibleResults && membershipFilter === 'joined'}
  <EmptyState icon="icon-[uil--comments]" title={m('room.directory.empty_joined')} />
{:else if !hasVisibleResults}
  <EmptyState icon="icon-[uil--check-circle]" title={m('room.directory.empty_not_joined')} />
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
      onready={() => changeSearch('')}
      onopenroom={openCreatedRoom}
      onopensettings={(id) => openCreatedRoom(id, true)}
    />
  {/await}
{/if}
