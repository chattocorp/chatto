<script lang="ts">
  import { roomReference, archiveRoomLabel, archiveRoomPrompt } from '$lib/render/roomWording';
  import { userPreferences } from '$lib/state/userPreferences.svelte';
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import CreateRoom from '$lib/CreateRoom.svelte';
  import type {
    AdminRoomGroup as GroupState,
    AdminRoomInfo as RoomInfo,
    AdminRoomLayoutStore,
    AdminSidebarItem,
    AdminSidebarLinkInfo,
    GroupReorderResult,
    RoomMoveFlushResult
  } from '$lib/state/server/adminRoomLayout';
  import {
    ConfirmDialog,
    EmptyState,
    FormDialog,
    Hint,
    Pill,
    ToggleChip,
    LoadingDots,
    PaneHeader
  } from '$lib/ui';
  import { Button, TextInput } from '$lib/ui/form';
  import { toast } from '$lib/ui/toast';
  import { flip } from 'svelte/animate';
  import { dragHandle, dragHandleZone, dndzone, type DndEvent } from 'svelte-dnd-action';
  import RoomName from '$lib/components/chat/RoomName.svelte';
  import { m } from '$lib/i18n/messages';
  import { errorMessage } from '$lib/utils/errorMessage';

  let {
    layout,
    serverSegment,
    onroomcreated
  }: {
    layout: AdminRoomLayoutStore;
    serverSegment: string;
    onroomcreated?: () => void;
  } = $props();

  type DndRoomItem = AdminSidebarItem & { id: string };
  type DndGroupItem = GroupState & { id: string };

  let renderGroups = $derived(
    layout.groups.map((group) => ({
      ...group,
      rooms: group.rooms ?? [],
      items: group.items ?? []
    }))
  );

  // --- Set creation modal ---

  let createGroupDialogVisible = $state(false);
  let newGroupName = $state('');

  function openCreateGroup() {
    newGroupName = '';
    createGroupDialogVisible = true;
  }

  async function handleCreateGroupSubmit(e: Event) {
    e.preventDefault();
    const name = newGroupName.trim();
    if (!name) return;

    const result = await layout.createGroup(name);
    if (!result.ok) {
      toast.error(m('room.management.create_group_failed', { error: errorMessage(result.error) }));
      return;
    }
    newGroupName = '';
    createGroupDialogVisible = false;
    toast.success(m('room.management.group_created'));
  }

  let deleteGroupConfirmDialogVisible = $state(false);
  let deleteGroupConfirm = $state<GroupState | null>(null);

  function confirmDeleteGroup(group: GroupState) {
    deleteGroupConfirm = group;
    deleteGroupConfirmDialogVisible = true;
  }

  async function deleteGroup() {
    if (!deleteGroupConfirm) return;
    const target = deleteGroupConfirm;
    const result = await layout.deleteGroup(target.id);
    deleteGroupConfirmDialogVisible = false;
    deleteGroupConfirm = null;
    if (!result.ok) {
      toast.error(m('room.management.delete_group_failed', { error: errorMessage(result.error) }));
      return;
    }
    toast.success(m('room.management.group_deleted'));
  }

  // --- Drag-and-drop handlers ---

  let roomDragGeneration: number | null = null;
  let groupDragGeneration: number | null = null;

  function handleRoomMoveResult(result: RoomMoveFlushResult | null) {
    if (!result) return;
    if (!result.ok) {
      for (const failure of result.failures) {
        const error = errorMessage(failure.error);
        toast.error(
          failure.step === 'moveRoom'
            ? m('admin.rooms_admin.move_room_failed', { error })
            : failure.step === 'moveLink'
              ? m('admin.rooms_admin.move_link_failed', { error })
              : m('admin.rooms_admin.reorder_rooms_failed', { error })
        );
      }
      return;
    }
    if (result.movedCount > 0) {
      toast.success(
        result.movedCount === 1
          ? m('admin.rooms_admin.item_moved_one')
          : m('admin.rooms_admin.item_moved_many', { count: result.movedCount })
      );
    }
  }

  function handleGroupReorderResult(result: GroupReorderResult) {
    if (!result.ok) {
      toast.error(
        m('room.management.reorder_groups_failed', { error: errorMessage(result.error) })
      );
    }
  }

  function handleGroupConsider(groupId: string, e: CustomEvent<DndEvent<DndRoomItem>>) {
    roomDragGeneration = layout.handleRoomDragConsider(groupId, e.detail.items, roomDragGeneration);
  }

  async function handleGroupFinalize(groupId: string, e: CustomEvent<DndEvent<DndRoomItem>>) {
    const dragGeneration = roomDragGeneration;
    // Cross-group moves emit finalize on both zones in the same task. Keep the
    // token through that task, then prevent any later callback from belonging
    // to this completed or destroyed editor lifecycle.
    queueMicrotask(() => {
      if (roomDragGeneration === dragGeneration) roomDragGeneration = null;
    });
    const result = await layout.handleRoomDragFinalize(groupId, e.detail.items, dragGeneration);
    handleRoomMoveResult(result);
  }

  function handleGroupsConsider(e: CustomEvent<DndEvent<DndGroupItem>>) {
    groupDragGeneration = layout.handleGroupsConsider(
      e.detail.items,
      e.detail.info?.id ?? null,
      groupDragGeneration
    );
  }

  async function handleGroupsFinalize(e: CustomEvent<DndEvent<DndGroupItem>>) {
    const dragGeneration = groupDragGeneration;
    groupDragGeneration = null;
    const result = await layout.handleGroupsFinalize(e.detail.items, dragGeneration);
    handleGroupReorderResult(result);
  }

  // --- Room archiving ---

  let unarchiveConfirmDialogVisible = $state(false);
  let unarchiveConfirmRoom = $state<RoomInfo | null>(null);

  function confirmUnarchiveRoom(room: RoomInfo) {
    unarchiveConfirmRoom = room;
    unarchiveConfirmDialogVisible = true;
  }

  async function unarchiveRoom() {
    if (!unarchiveConfirmRoom) return;
    const roomId = unarchiveConfirmRoom.id;
    unarchiveConfirmDialogVisible = false;
    const result = await layout.unarchiveRoom(roomId);

    if (!result.ok) {
      toast.error(
        m('admin.rooms_admin.unarchive_room_failed', { error: errorMessage(result.error) })
      );
    } else {
      toast.success(m('admin.rooms_admin.room_unarchived'));
    }
    unarchiveConfirmRoom = null;
  }

  function cancelUnarchive() {
    unarchiveConfirmDialogVisible = false;
    unarchiveConfirmRoom = null;
  }

  let archiveConfirmDialogVisible = $state(false);
  let archiveConfirmRoom = $state<RoomInfo | null>(null);

  function confirmArchiveRoom(room: RoomInfo) {
    archiveConfirmRoom = room;
    archiveConfirmDialogVisible = true;
  }

  async function archiveRoom() {
    if (!archiveConfirmRoom) return;
    const roomId = archiveConfirmRoom.id;
    archiveConfirmDialogVisible = false;
    const result = await layout.archiveRoom(roomId);

    if (!result.ok) {
      toast.error(m('room.management.archive_room_failed', { error: errorMessage(result.error) }));
    } else {
      toast.success(m('room.management.room_archived'));
    }

    archiveConfirmRoom = null;
  }

  function cancelArchive() {
    archiveConfirmDialogVisible = false;
    archiveConfirmRoom = null;
  }

  // --- Resource settings navigation ---

  function openGroupSettings(group: GroupState) {
    goto(
      resolve('/chat/[serverId]/manage/room-groups/[groupId]', {
        serverId: serverSegment,
        groupId: group.id
      })
    );
  }

  function openRoomSettings(room: RoomInfo) {
    goto(
      resolve('/chat/[serverId]/manage/rooms/[roomId]', {
        serverId: serverSegment,
        roomId: room.id
      })
    );
  }

  // --- Room creation modal ---

  let createRoomDialogVisible = $state(false);
  let createRoomGroupId = $state<string | null>(null);

  function openCreateRoom(group: GroupState) {
    createRoomGroupId = group.id;
    createRoomDialogVisible = true;
  }

  function handleRoomCreated(roomId: string) {
    createRoomDialogVisible = false;
    createRoomGroupId = null;
    toast.success(m('room.management.room_created'));
    layout.handleRoomCreated();
    onroomcreated?.();
    void goto(
      resolve('/chat/[serverId]/manage/rooms/[roomId]', {
        serverId: serverSegment,
        roomId
      })
    );
  }

  // --- Sidebar link editing ---

  let linkDialogVisible = $state(false);
  let editingLinkId = $state<string | null>(null);
  let linkGroupId = $state<string | null>(null);
  let linkLabel = $state('');
  let linkUrl = $state('');

  function openCreateLink(group: GroupState) {
    editingLinkId = null;
    linkGroupId = group.id;
    linkLabel = '';
    linkUrl = '';
    linkDialogVisible = true;
  }

  function openEditLink(link: AdminSidebarLinkInfo) {
    editingLinkId = link.id;
    linkGroupId = null;
    linkLabel = link.label;
    linkUrl = link.url;
    linkDialogVisible = true;
  }

  async function handleLinkSubmit(e: Event) {
    e.preventDefault();
    const label = linkLabel.trim();
    const url = linkUrl.trim();
    if (!label || !url) return;

    const result = editingLinkId
      ? await layout.updateSidebarLink(editingLinkId, label, url)
      : linkGroupId
        ? await layout.createSidebarLink(linkGroupId, label, url)
        : { ok: false as const, error: new Error('No group selected') };

    if (!result.ok) {
      toast.error(m('room.management.save_link_failed', { error: errorMessage(result.error) }));
      return;
    }

    toast.success(
      editingLinkId ? m('room.management.link_updated') : m('room.management.link_created')
    );
    linkDialogVisible = false;
  }

  let deleteLinkConfirmDialogVisible = $state(false);
  let deleteLinkConfirm = $state<AdminSidebarLinkInfo | null>(null);

  function confirmDeleteLink(link: AdminSidebarLinkInfo) {
    deleteLinkConfirm = link;
    deleteLinkConfirmDialogVisible = true;
  }

  async function deleteLink() {
    if (!deleteLinkConfirm) return;
    const result = await layout.deleteSidebarLink(deleteLinkConfirm.id);
    deleteLinkConfirmDialogVisible = false;
    deleteLinkConfirm = null;
    if (!result.ok) {
      toast.error(m('room.management.delete_link_failed', { error: errorMessage(result.error) }));
      return;
    }
    toast.success(m('room.management.link_deleted'));
  }
</script>

{#snippet iconButton(opts: {
  icon: string;
  title: string;
  onclick: () => void;
  disabled?: boolean;
  tone?: 'neutral' | 'warning' | 'danger';
  pressed?: boolean;
})}
  <ToggleChip
    tone={opts.tone ?? 'neutral'}
    square
    pressed={opts.pressed}
    title={opts.title}
    disabled={opts.disabled}
    onclick={(e) => {
      e.stopPropagation();
      opts.onclick();
    }}
  >
    <span class={['iconify text-base', opts.icon]} role="img" aria-label={opts.title}></span>
  </ToggleChip>
{/snippet}

{#snippet roomActions(room: DndRoomItem)}
  {#if room.kind === 'room'}
    {@const roomInfo = room.room}
    {@render iconButton({
      icon: 'icon-[uil--pen]',
      title: m('admin.rooms_admin.edit_room_action'),
      onclick: () => openRoomSettings(roomInfo)
    })}
    {#if roomInfo.archived}
      {@render iconButton({
        icon: 'icon-[uil--redo] rtl:-scale-x-100',
        title: m('admin.rooms_admin.unarchive_room'),
        disabled: layout.archivingRoomId === roomInfo.id,
        onclick: () => confirmUnarchiveRoom(roomInfo)
      })}
    {:else}
      {@render iconButton({
        icon: 'icon-[uil--archive]',
        title: archiveRoomLabel(roomInfo.isConversation),
        tone: 'warning',
        disabled: layout.archivingRoomId === roomInfo.id,
        onclick: () => confirmArchiveRoom(roomInfo)
      })}
    {/if}
  {:else}
    {@render iconButton({
      icon: 'icon-[uil--pen]',
      title: m('room.management.edit_link'),
      onclick: () => openEditLink(room.link)
    })}
    {@render iconButton({
      icon: 'icon-[uil--trash-alt]',
      title: m('room.management.delete_link'),
      tone: 'danger',
      onclick: () => confirmDeleteLink(room.link)
    })}
  {/if}
{/snippet}

<div class="pane-page">
  <PaneHeader title={m('admin.rooms_admin.title')} subtitle={m('admin.rooms_admin.subtitle')} />

  <div class="flex flex-col gap-4 overflow-y-auto p-6">
    {#if layout.loading}
      <LoadingDots class="h-48 w-full" label={m('admin.rooms_admin.loading')} />
    {:else if layout.error}
      <Hint tone="danger">{errorMessage(layout.error)}</Hint>
    {:else}
      {#if renderGroups.length === 0}
        <EmptyState icon="icon-[uil--layer-group]" title={m('admin.rooms_admin.empty_groups')}>
          {m('admin.rooms_admin.empty_groups_body')}
        </EmptyState>
      {:else}
        <Hint>{m('admin.rooms_admin.drag_hint')}</Hint>
      {/if}

      <div
        class="flex flex-col gap-4"
        use:dndzone={{
          items: renderGroups,
          flipDurationMs: 200,
          dropTargetStyle: {},
          type: 'groups'
        }}
        onconsider={handleGroupsConsider}
        onfinalize={handleGroupsFinalize}
      >
        {#each renderGroups as group (group.id)}
          <section
            animate:flip={{ duration: userPreferences.reducedMotion ? 0 : 200 }}
            class={[
              'shrink-0 overflow-hidden panel-shell panel-shell-raised transition-shadow',
              layout.draggingGroupId === group.id && 'shadow-lg ring-1 ring-action/30'
            ]}
          >
            <header class="group-header flex items-center gap-3 panel-header px-6 py-3">
              <span
                role="button"
                tabindex="0"
                class="iconify icon-[uil--draggabledots] shrink-0 cursor-grab text-lg text-muted hover:text-text"
                title={m('room.management.drag_group')}
                aria-label={m('room.management.drag_group')}
              ></span>

              <div class="flex min-w-0 flex-1 items-center gap-2">
                <h2 class="truncate text-lg font-semibold">{group.name}</h2>
                <Pill tone="muted">{group.items.length}</Pill>
              </div>

              <div class="flex items-center gap-2">
                {#if group.canCreateRoom}
                  <Button variant="secondary" size="sm" onclick={() => openCreateRoom(group)}>
                    <span aria-hidden="true" class="iconify icon-[uil--plus]"></span>
                    {m('room.management.new_room')}
                  </Button>
                {/if}
                <Button variant="secondary" size="sm" onclick={() => openCreateLink(group)}>
                  <span aria-hidden="true" class="iconify icon-[uil--external-link-alt]"></span>
                  {m('room.management.new_link')}
                </Button>
                <div class="flex items-center gap-1.5">
                  {@render iconButton({
                    icon: 'icon-[uil--pen]',
                    title: m('admin.rooms_admin.rename_group_action'),
                    onclick: () => openGroupSettings(group)
                  })}
                  {@render iconButton({
                    icon: 'icon-[uil--trash-alt]',
                    title:
                      group.items.length === 0
                        ? m('room.management.delete_group')
                        : m('admin.rooms_admin.delete_group_blocked'),
                    tone: 'danger',
                    disabled: group.items.length > 0,
                    onclick: () => confirmDeleteGroup(group)
                  })}
                </div>
              </div>
            </header>

            <div class="px-1 pb-1">
              <div
                class="selectable-list min-h-12 overflow-hidden panel-inset"
                use:dragHandleZone={{
                  items: group.items,
                  flipDurationMs: 200,
                  dropTargetStyle: {
                    outline: '2px dashed var(--color-action)',
                    'outline-offset': '-2px',
                    'border-radius': '0.5rem',
                    'background-color': 'color-mix(in srgb, var(--color-action) 5%, transparent)'
                  },
                  type: 'rooms'
                }}
                onconsider={(e) => handleGroupConsider(group.id, e)}
                onfinalize={(e) => handleGroupFinalize(group.id, e)}
              >
                {#each group.items as room (room.id)}
                  <div
                    animate:flip={{ duration: userPreferences.reducedMotion ? 0 : 200 }}
                    class={[
                      'group flex cursor-grab items-center gap-3 selectable-list-item py-2 ps-3 pe-4',
                      room.kind === 'room' && room.room.archived && 'opacity-60'
                    ]}
                  >
                    <span
                      use:dragHandle
                      class="iconify icon-[uil--draggabledots] shrink-0 cursor-grab text-lg text-muted hover:text-text"
                      role="button"
                      aria-label={m('room.management.drag_room')}
                    ></span>
                    <div class="min-w-0 flex-1">
                      {#if room.kind === 'room'}
                        <div class="flex min-w-0 items-start gap-2">
                          <div class="min-w-0 flex-1">
                            <div class="flex min-w-0 items-center gap-2">
                              <span class="min-w-0 truncate font-medium">
                                <RoomName
                                  name={room.room.name || m('common.group_conversation')}
                                  format={room.room.format}
                                  isPrivate={room.room.isPrivate}
                                  truncate
                                />
                              </span>
                              {#if room.room.isUniversal}
                                <Pill
                                  tone="action"
                                  title={m('admin.rooms_admin.universal_room')}
                                  paddingClass="px-1.5 py-0.5"
                                  class="inline-flex shrink-0 items-center gap-1"
                                >
                                  <span class="iconify icon-[uil--globe] text-xs" aria-hidden="true"
                                  ></span>
                                  {m('admin.rooms_admin.universal')}
                                </Pill>
                              {/if}
                              {#if room.room.archived}
                                <Pill tone="muted" paddingClass="px-1.5 py-0.5" class="shrink-0"
                                  >{m('admin.rooms_admin.archived')}</Pill
                                >
                              {/if}
                            </div>
                            {#if room.room.description}
                              <p class="truncate text-sm text-muted">{room.room.description}</p>
                            {/if}
                          </div>
                        </div>
                      {:else}
                        <div class="flex min-w-0 items-baseline gap-1.5">
                          <span
                            aria-hidden="true"
                            class="iconify icon-[uil--external-link-alt] text-muted"
                          ></span>
                          <span class="truncate font-medium">{room.link.label}</span>
                        </div>
                        <p class="truncate text-sm text-muted">{room.link.url}</p>
                      {/if}
                    </div>
                    <div class="flex items-center gap-1.5">
                      {@render roomActions(room)}
                    </div>
                  </div>
                {:else}
                  <div class="px-3 py-4 text-center text-sm text-muted">
                    {m('admin.rooms_admin.drop_rooms')}
                  </div>
                {/each}
              </div>
            </div>
          </section>
        {/each}
      </div>

      <div class="flex justify-center">
        <Button variant="secondary" onclick={openCreateGroup}>
          <span aria-hidden="true" class="iconify icon-[uil--plus]"></span>
          {m('room.management.new_group')}
        </Button>
      </div>
    {/if}
  </div>
</div>

{#if createRoomDialogVisible && createRoomGroupId}
  <CreateRoom
    bind:visible={createRoomDialogVisible}
    groupId={createRoomGroupId}
    groups={layout.groups.filter((group) => group.canCreateRoom)}
    onclose={() => (createRoomGroupId = null)}
    onroomcreated={handleRoomCreated}
  />
{/if}

<FormDialog
  bind:visible={createGroupDialogVisible}
  title={m('room.management.create_group')}
  size="sm"
  submitLabel={m('room.management.create_group')}
  submitIcon="iconify icon-[uil--plus]"
  disabled={!newGroupName.trim()}
  onsubmit={handleCreateGroupSubmit}
  onclose={() => (createGroupDialogVisible = false)}
>
  <TextInput
    id="new-group-name"
    label={m('room.management.group_name')}
    bind:value={newGroupName}
    placeholder={m('room.management.group_name_placeholder')}
  />
</FormDialog>

<FormDialog
  bind:visible={linkDialogVisible}
  title={editingLinkId ? m('room.management.edit_link') : m('room.management.create_link')}
  size="sm"
  submitLabel={editingLinkId ? m('rbac.role_form.save') : m('room.management.create_link')}
  submitIcon={editingLinkId ? undefined : 'iconify icon-[uil--plus]'}
  disabled={!linkLabel.trim() || !linkUrl.trim()}
  onsubmit={handleLinkSubmit}
  onclose={() => (linkDialogVisible = false)}
>
  <TextInput id="sidebar-link-label" label={m('room.management.label')} bind:value={linkLabel} />
  <TextInput
    id="sidebar-link-url"
    label={m('room.management.url')}
    bind:value={linkUrl}
    placeholder={m('room.management.link_url_placeholder')}
  />
</FormDialog>

{#if deleteGroupConfirmDialogVisible && deleteGroupConfirm}
  <ConfirmDialog
    title={m('room.management.delete_group')}
    actionLabel={m('room.management.delete_group')}
    actionIcon="iconify icon-[uil--trash-alt]"
    onconfirm={deleteGroup}
    onclose={() => {
      deleteGroupConfirmDialogVisible = false;
      deleteGroupConfirm = null;
    }}
  >
    {m('room.management.delete_group_prompt', { name: deleteGroupConfirm.name })}
  </ConfirmDialog>
{/if}

{#if deleteLinkConfirmDialogVisible && deleteLinkConfirm}
  <ConfirmDialog
    title={m('room.management.delete_link')}
    actionLabel={m('room.management.delete_link')}
    actionIcon="iconify icon-[uil--trash-alt]"
    tone="danger"
    onconfirm={deleteLink}
    onclose={() => {
      deleteLinkConfirmDialogVisible = false;
      deleteLinkConfirm = null;
    }}
  >
    {m('room.management.delete_link_prompt', { label: deleteLinkConfirm.label })}
  </ConfirmDialog>
{/if}

{#if archiveConfirmDialogVisible && archiveConfirmRoom}
  <ConfirmDialog
    title={archiveRoomLabel(archiveConfirmRoom.isConversation)}
    tone="warning"
    actionLabel={archiveRoomLabel(archiveConfirmRoom.isConversation)}
    actionIcon="iconify icon-[uil--archive]"
    loading={!!layout.archivingRoomId}
    onconfirm={archiveRoom}
    onclose={cancelArchive}
  >
    {archiveRoomPrompt(
      archiveConfirmRoom,
      archiveConfirmRoom.name || m('common.group_conversation')
    )}
  </ConfirmDialog>
{/if}

{#if unarchiveConfirmDialogVisible && unarchiveConfirmRoom}
  <ConfirmDialog
    title={m('admin.rooms_admin.unarchive_room')}
    tone="warning"
    actionLabel={m('admin.rooms_admin.unarchive_room')}
    actionIcon="iconify icon-[uil--redo] rtl:-scale-x-100"
    loading={!!layout.archivingRoomId}
    onconfirm={unarchiveRoom}
    onclose={cancelUnarchive}
  >
    {m('admin.rooms_admin.unarchive_room_prompt', {
      room: roomReference(unarchiveConfirmRoom.name, unarchiveConfirmRoom.isConversation)
    })}
  </ConfirmDialog>
{/if}
