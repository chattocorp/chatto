<!-- @component Immediate relative moves for the rooms and links visible to this group manager. -->
<script lang="ts">
  import { tick } from 'svelte';
  import { focusIfLost, rememberActionFocus } from '$lib/utils/focusIfLost';
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { serverIdToSegment } from '$lib/navigation';
  import { useServerScope } from '$lib/state/servers/scope.svelte';
  import { createAdminRoomLayoutAPI } from '$lib/api/adminRoomLayout';
  import { createRoomCommandAPI } from '@chatto/client/api/rooms';
  import { useRoomGroupManagement } from '../roomGroupManagementContext';
  import type { LayoutEntry } from '../roomGroupLayout.svelte';
  import { archiveRoomPrompt, roomReference } from '$lib/render/roomWording';
  import { roomIcon } from '$lib/render/roomIcon';
  import { m } from '$lib/i18n/messages';
  import {
    ConfirmDialog,
    LoadRetry,
    FormDialog,
    LoadingDots,
    MenuSection,
    MenuItem,
    Panel,
    SortableRow
  } from '$lib/ui';
  import { Button, Select } from '$lib/ui/form';
  import { toast } from '$lib/ui/toast';
  import { errorMessage } from '$lib/utils/errorMessage';
  import CreateRoom from '$lib/CreateRoom.svelte';
  import SidebarLinkDialog from './SidebarLinkDialog.svelte';
  const scope = useServerScope();
  const serverId = serverIdToSegment(scope.serverId);
  const detail = useRoomGroupManagement();
  const layout = detail.layout;
  // The parent keys this page by group. Pending moves keep their original destination.
  const sourceId = detail.groupId;
  // Wait only on re-entry. The list that started the queue still accepts quick moves.
  const previous = layout.pendingMoves.get(sourceId);
  let waiting = $state(!!previous);
  void previous?.then(() => (waiting = false));
  function trackMoves(drained: Promise<void>) {
    layout.pendingMoves.set(sourceId, drained);
    void drained.then(() => {
      if (layout.pendingMoves.get(sourceId) === drained) layout.pendingMoves.delete(sourceId);
    });
  }
  const api = scope.connection.getAPI(createAdminRoomLayoutAPI);
  const roomApi = scope.connection.getAPI(createRoomCommandAPI);
  function row(entry: LayoutEntry) {
    const link = entry.kind === 'link';
    return {
      entry,
      id: entry.id,
      name: link ? entry.link.label : entry.room.name || m('common.group_conversation'),
      description: link ? entry.link.url : entry.room.description,
      url: link,
      icon: link
        ? { className: 'iconify icon-[uil--external-link-alt]', text: '' }
        : roomIcon(entry.room),
      pill: link
        ? m('admin.layout.link')
        : entry.room.isUniversal
          ? m('admin.rooms_admin.universal')
          : undefined
    };
  }
  type Row = ReturnType<typeof row>;
  const active = $derived(layout.items.map(row));
  const destinations = $derived(layout.destinations.map((g) => ({ label: g.name, value: g.id })));
  const archived = $derived(
    layout.archived.map((entry) => ({
      ...row(entry),
      hideMenu: !destinations.length && entry.kind === 'room' && !entry.manageable
    }))
  );
  let add = $state<HTMLAnchorElement | HTMLButtonElement>();
  let creating = $state<'link' | 'room'>();
  let dialog = $state<{
    kind: 'edit' | 'delete' | 'move' | 'archive' | 'unarchive';
    id: string;
    archived: boolean;
  }>();
  let destination = $state('');
  let saving = $state(false);
  const target = $derived(
    (dialog?.archived ? archived : active).find((item) => item.id === dialog?.id)
  );
  const selected = $derived(destinations.find((g) => g.value === destination));
  const available = $derived(
    target &&
      (dialog?.kind === 'move'
        ? destinations.length > 0
        : target.entry.kind === 'link' || target.entry.manageable)
  );
  let activeList = $state<{ focusHandle(id: string): void }>();
  const archivedButtons = $state<Record<string, HTMLAnchorElement | HTMLButtonElement | undefined>>(
    {}
  );
  let restoring = $state<{ id: string; index: number }>();
  // reactive-escape-hatch: focus the next archive or the restored handle when its live row arrives.
  $effect(() => {
    if (!restoring || archived.some((row) => row.id === restoring?.id)) return;
    const { index, id } = restoring;
    const next = archived
      .slice(index)
      .concat(archived.slice(0, index).reverse())
      .find((row) => archivedButtons[row.id]);
    if (!next && !active.some((row) => row.id === id)) return;
    restoring = undefined;
    focusIfLost(next ? archivedButtons[next.id] : undefined, () => activeList?.focusHandle(id));
  });
  function fallback() {
    add?.focus({ preventScroll: true });
  }
  function close() {
    if (dialog && !target && !restoring) void tick().then(() => focusIfLost(undefined, fallback));
    dialog = undefined;
    destination = '';
  }
  // reactive-escape-hatch: invalidate stale dialog actions and announce a concurrent removal once.
  $effect(() => {
    if (!dialog || saving) return;
    if (!available) {
      if (!target) toast.error(m('admin.layout.gone'));
      close();
    } else if (destination && !selected) destination = '';
  });
  async function move(item: Row, before?: Row) {
    try {
      await layout.move(sourceId, item.entry, before?.entry);
    } catch (error) {
      toast.error(m('admin.rooms_admin.reorder_rooms_failed', { error: errorMessage(error) }));
      throw error;
    }
  }
  function openRoom(roomId: string, settings = false) {
    creating = undefined;
    void goto(
      settings
        ? resolve('/chat/[serverId]/manage/rooms/[roomId]', { serverId, roomId })
        : resolve('/chat/[serverId]/[roomId]', { serverId, roomId })
    );
  }
  async function confirm() {
    if (!target || !dialog || saving) return;
    const { entry } = target;
    const kind = dialog.kind;
    const restoreFocus = rememberActionFocus();
    const archiveIndex = archived.findIndex((item) => item.id === target?.id);
    saving = true;
    try {
      if (kind === 'move' && selected) {
        const group = selected;
        await layout.move(sourceId, entry, undefined, group.value);
        toast.success(m('admin.layout.moved', { group: group.label }));
      } else if (kind === 'delete' && entry.kind === 'link') {
        await api.deleteSidebarLink(entry.link.id);
        toast.success(m('room.management.link_deleted'));
      } else if (entry.kind === 'room' && entry.manageable) {
        if (kind === 'archive') {
          await roomApi.archiveRoom(entry.room.id);
          toast.success(m('room.management.room_archived'));
        } else if (kind === 'unarchive') {
          await roomApi.unarchiveRoom(entry.room.id);
          restoring = { id: entry.id, index: archiveIndex };
          toast.success(m('admin.rooms_admin.room_unarchived'));
        }
      }
      close();
      if (kind !== 'move') layout.refresh();
    } catch (error) {
      if (kind !== 'move') layout.refresh();
      const args = { error: errorMessage(error) };
      toast.error(
        kind === 'move'
          ? entry.kind === 'link'
            ? m('admin.rooms_admin.move_link_failed', args)
            : m('admin.rooms_admin.move_room_failed', args)
          : kind === 'delete'
            ? m('room.management.delete_link_failed', args)
            : kind === 'archive'
              ? m('room.management.archive_room_failed', args)
              : m('admin.rooms_admin.unarchive_room_failed', args)
      );
    } finally {
      saving = false;
      await restoreFocus();
    }
  }
</script>

{#snippet rowActions(item: Row, done: () => void, isArchived: boolean)}
  {@const entry = item.entry}
  {#if destinations.length}
    <MenuSection
      ><MenuItem
        icon="icon-[uil--folder]"
        onclick={() => {
          dialog = { id: item.id, kind: 'move', archived: isArchived };
          done();
        }}>{m('admin.layout.to_group')}</MenuItem
      ></MenuSection
    >
  {/if}
  {#if entry.kind === 'link'}
    <MenuSection>
      <MenuItem
        icon="icon-[uil--pen]"
        onclick={() => {
          dialog = { id: item.id, kind: 'edit', archived: false };
          done();
        }}>{m('room.management.edit_link')}</MenuItem
      >
      <MenuItem
        tone="danger"
        icon="icon-[uil--trash-alt]"
        onclick={() => {
          dialog = { id: item.id, kind: 'delete', archived: false };
          done();
        }}>{m('room.management.delete_link')}</MenuItem
      >
    </MenuSection>
  {:else if entry.manageable}
    <MenuSection>
      <MenuItem
        icon="icon-[uil--setting]"
        href={resolve('/chat/[serverId]/manage/rooms/[roomId]', {
          serverId,
          roomId: entry.room.id
        })}
        onclick={done}>{m('admin.rooms_admin.edit_room_action')}</MenuItem
      >
      {#if !isArchived}<MenuItem
          icon="icon-[uil--archive]"
          onclick={() => {
            dialog = { id: item.id, kind: 'archive', archived: false };
            done();
          }}>{m('room.management.archive_room')}</MenuItem
        >{/if}
    </MenuSection>
  {/if}
{/snippet}
{#if layout.error}<LoadRetry message={errorMessage(layout.error)} onretry={layout.retry} />
{:else if layout.loading || waiting}<LoadingDots
    class="h-48"
    label={m('admin.rooms_admin.loading')}
  />
{:else}
  <p class="text-sm text-muted">{m('admin.layout.hint')}</p>
  <Panel title={m('admin.layout.items')} count={active.length} layout="flush" compactActions>
    {#snippet actions()}
      <Button
        bind:element={add}
        size="compact"
        variant="secondary"
        onclick={() => (creating = 'link')}
        ><span class="iconify icon-[uil--link]" aria-hidden="true"></span>{m(
          'room.management.new_link'
        )}</Button
      >
      {#if layout.canCreate}<Button
          size="compact"
          variant="secondary"
          onclick={() => (creating = 'room')}
          ><span class="iconify icon-[uil--plus]" aria-hidden="true"></span>{m(
            'room.management.new_room'
          )}</Button
        >{/if}
    {/snippet}
    {#if !active.length}<p class="p-4 text-sm text-muted">{m('admin.layout.empty')}</p>{/if}
    <SortableRow
      bind:this={activeList}
      items={active}
      label={m('admin.layout.items')}
      {move}
      canSave={() => layout.canSave(sourceId)}
      onqueue={trackMoves}
      {fallback}
    >
      {#snippet commands(item, done)}{@render rowActions(item, done, false)}{/snippet}
    </SortableRow>
  </Panel>
  {#if layout.loadingArchives}<LoadingDots class="h-12" />
  {:else if layout.archiveError}
    <Panel title={m('admin.rooms_admin.archived')}
      ><LoadRetry message={m('admin.layout.archive_error')} onretry={layout.retryArchives} /></Panel
    >
  {:else if archived.length}
    <Panel title={m('admin.rooms_admin.archived')} count={archived.length} layout="flush">
      <SortableRow items={archived} label={m('admin.rooms_admin.archived')}>
        {#snippet extra(item)}
          {#if item.entry.kind === 'room' && item.entry.manageable}
            <Button
              bind:element={archivedButtons[item.id]}
              label={m('admin.rooms_admin.unarchive_named', {
                room: roomReference(item.entry.room.name)
              })}
              variant="ghost"
              size="compact"
              onclick={() => (dialog = { kind: 'unarchive', id: item.id, archived: true })}
              ><span aria-hidden="true" class="iconify icon-[uil--history] rtl:-scale-x-100"
              ></span><span class="hidden @min-[40rem]:inline"
                >{m('admin.rooms_admin.unarchive_room')}</span
              ></Button
            >
          {/if}
        {/snippet}
        {#snippet commands(item, done)}{@render rowActions(item, done, true)}{/snippet}
      </SortableRow></Panel
    >
  {/if}
{/if}
{#if creating === 'room'}
  <CreateRoom
    group={detail.group}
    canCreate={layout.canCreate}
    onclose={() => (creating = undefined)}
    onopenroom={openRoom}
    onopensettings={(id) => openRoom(id, true)}
  />
{:else if creating === 'link'}
  <SidebarLinkDialog
    groupId={detail.groupId}
    onclose={() => {
      creating = undefined;
      void tick().then(fallback);
    }}
  />
{:else if target && dialog && available}
  {@const entry = target.entry}
  {#if dialog.kind === 'edit' && entry.kind === 'link'}
    <SidebarLinkDialog groupId={detail.groupId} link={entry.link} onclose={close} />
  {:else if dialog.kind === 'move'}
    <FormDialog
      visible
      title={m('admin.layout.move', { name: target.name })}
      size="sm"
      submitLabel={entry.kind === 'room'
        ? m('admin.layout.move_room')
        : m('admin.layout.move_link')}
      disabled={!selected}
      loading={saving}
      onsubmit={confirm}
      onclose={close}
    >
      <Select
        id="destination-group"
        label={m('admin.layout.destination')}
        placeholder={m('admin.layout.select_group')}
        bind:value={destination}
        options={destinations}
      />
      <p class="text-sm text-muted">
        {entry.kind === 'room' ? m('admin.layout.room_warning') : m('admin.layout.link_warning')}
      </p>
    </FormDialog>
  {:else}
    {@const title =
      entry.kind === 'link'
        ? m('room.management.delete_link')
        : dialog.kind === 'archive'
          ? m('room.management.archive_room')
          : m('admin.rooms_admin.unarchive_room')}
    <ConfirmDialog
      {title}
      actionLabel={title}
      actionIcon={entry.kind === 'link'
        ? 'iconify icon-[uil--trash-alt]'
        : dialog.kind === 'archive'
          ? 'iconify icon-[uil--archive]'
          : undefined}
      tone={entry.kind === 'link' ? 'danger' : dialog.kind === 'archive' ? 'warning' : 'info'}
      loading={saving}
      onconfirm={confirm}
      onclose={close}
    >
      {entry.kind === 'link'
        ? m('room.management.delete_link_prompt', { label: entry.link.label })
        : dialog.kind === 'archive'
          ? archiveRoomPrompt(entry.room, target.name)
          : m('admin.rooms_admin.unarchive_room_prompt', { room: roomReference(entry.room.name) })}
    </ConfirmDialog>
  {/if}
{/if}
