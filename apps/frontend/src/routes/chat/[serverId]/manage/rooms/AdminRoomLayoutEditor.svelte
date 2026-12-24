<!-- @component Manage the server's group order. Each group links to its own layout. -->
<script lang="ts">
  import { Code, isConnectCode } from '@chatto/client/api/connect';
  import { tick } from 'svelte';
  import { rememberActionFocus } from '$lib/utils/focusIfLost';
  import { resolve } from '$app/paths';
  import {
    ConfirmDialog,
    EmptyState,
    FormDialog,
    LoadingDots,
    LoadRetry,
    PaneHeader,
    PaneContent,
    Panel,
    MenuSection,
    MenuItem,
    SortableRow
  } from '$lib/ui';
  import { Button, TextInput } from '$lib/ui/form';
  import type { AdminRoomLayout } from '$lib/query/adminRoomLayout.svelte';
  import type { AdminRoomGroup } from '$lib/api/adminRoomLayout';
  import { toast } from '$lib/ui/toast';
  import { m } from '$lib/i18n/messages';
  import { errorMessage } from '$lib/utils/errorMessage';
  let {
    layout,
    serverSegment,
    canSave
  }: { layout: AdminRoomLayout; serverSegment: string; canSave?: () => boolean } = $props();
  let createGroupDialogVisible = $state(false);
  let newGroupName = $state('');
  let deleting = $state<string>();
  let saving = $state(false);
  let list = $state<{ focusLink(id: string): void }>();
  let add = $state<HTMLAnchorElement | HTMLButtonElement>();
  const target = $derived(layout.groups.find((g) => g.id === deleting));
  function counts(group: AdminRoomGroup) {
    const archived = group.rooms.filter((r) => r.archived).length;
    const active = group.rooms.length - archived;
    const links = group.items.length - group.rooms.length;
    return (
      [
        active && m('admin.layout.rooms_count', { count: active }),
        links && m('admin.layout.links_count', { count: links }),
        archived && m('admin.layout.archived_count', { count: archived })
      ]
        .filter(Boolean)
        .join(' · ') || m('admin.layout.empty_group')
    );
  }
  const rows = $derived(
    layout.groups.map((g) => ({
      id: g.id,
      name: g.name,
      description: counts(g),
      nonempty: g.items.length > 0,
      href: resolve('/chat/[serverId]/manage/room-groups/[groupId]/layout', {
        serverId: serverSegment,
        groupId: g.id
      })
    }))
  );
  async function move(group: { id: string }, before?: { id: string }) {
    try {
      await layout.move(group.id, before?.id);
    } catch (error) {
      await layout.refresh();
      toast.error(m('room.management.reorder_groups_failed', { error: errorMessage(error) }));
      throw error;
    }
  }
  async function handleCreateGroupSubmit() {
    saving = true;
    try {
      const group = await layout.createGroup(newGroupName.trim());
      createGroupDialogVisible = false;
      toast.success(m('room.management.group_created'));
      // Unmount the dialog before moving focus so native close cannot return it to New group.
      await tick();
      if (group) list?.focusLink(group.id);
    } catch (error) {
      toast.error(m('room.management.create_group_failed', { error: errorMessage(error) }));
    } finally {
      saving = false;
    }
  }
  async function deleteGroup() {
    if (!target) return;
    const restoreFocus = rememberActionFocus();
    saving = true;
    try {
      await layout.deleteGroup(target.id);
      deleting = undefined;
      toast.success(m('room.management.group_deleted'));
    } catch (error) {
      toast.error(
        isConnectCode(error, Code.FailedPrecondition)
          ? m('admin.layout.blocked')
          : m('room.management.delete_group_failed', { error: errorMessage(error) })
      );
    } finally {
      saving = false;
      await restoreFocus();
    }
  }
</script>

{#snippet create()}
  <Button
    bind:element={add}
    size="compact"
    variant="secondary"
    onclick={() => {
      newGroupName = '';
      createGroupDialogVisible = true;
    }}
    ><span aria-hidden="true" class="iconify icon-[uil--plus]"></span>{m(
      'room.management.new_group'
    )}</Button
  >
{/snippet}
<div class="pane-page">
  <PaneHeader
    title={m('chat.management_nav.rooms')}
    subtitle={m('settings.overview.descriptions.rooms')}
  />
  <PaneContent>
    <div class="flex flex-col gap-6">
      {#if layout.error && !layout.initialized}<LoadRetry
          message={errorMessage(layout.error)}
          onretry={() => layout.refresh()}
        />
      {:else if !layout.initialized}<LoadingDots
          class="h-48"
          label={m('admin.rooms_admin.loading')}
        />
      {:else if !rows.length}<EmptyState title={m('admin.rooms_admin.empty_groups')}
          >{m('admin.rooms_admin.empty_groups_body')}{@render create()}</EmptyState
        >
      {:else}
        <p class="text-sm text-muted">{m('admin.layout.groups_hint')}</p>
        <Panel
          title={m('admin.layout.groups')}
          count={rows.length}
          compactActions
          noPadding
          actions={create}
        >
          <SortableRow
            bind:this={list}
            label={m('admin.layout.groups')}
            items={rows}
            {move}
            {canSave}
            fallback={() => add?.focus({ preventScroll: true })}
          >
            {#snippet commands(row, close)}
              <MenuSection
                ><MenuItem href={row.href} icon="icon-[uil--setting]" onclick={close}
                  >{m('room_list.open_group_settings')}</MenuItem
                ></MenuSection
              >
              <MenuSection
                ><MenuItem
                  tone="danger"
                  icon="icon-[uil--trash-alt]"
                  disabled={row.nonempty}
                  onclick={() => {
                    deleting = row.id;
                    close();
                  }}>{m('room.management.delete_group')}</MenuItem
                ></MenuSection
              >
            {/snippet}
          </SortableRow>
        </Panel>
      {/if}
    </div>
  </PaneContent>
</div>
{#if target}
  <ConfirmDialog
    title={m('room.management.delete_group')}
    actionLabel={m('room.management.delete_group')}
    actionIcon="iconify icon-[uil--trash-alt]"
    loading={saving}
    onconfirm={deleteGroup}
    onclose={() => (deleting = undefined)}
    >{m('room.management.delete_group_prompt', { name: target.name })}</ConfirmDialog
  >
{/if}
{#if createGroupDialogVisible}
  <FormDialog
    visible
    title={m('room.management.create_group')}
    size="sm"
    loading={saving}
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
{/if}
