<!-- @component General room-group settings with protection for unsaved changes. -->
<script lang="ts">
  import { goto } from '$app/navigation';
  import { createAdminRoomLayoutAPI } from '$lib/api/adminRoomLayout';
  import { Code, isConnectCode } from '@chatto/client/api/connect';
  import { m } from '$lib/i18n/messages';
  import { ConfirmDialog, Panel } from '$lib/ui';
  import { Button } from '$lib/ui/form';
  import { toast } from '$lib/ui/toast';
  import { errorMessage } from '$lib/utils/errorMessage';
  import { tick } from 'svelte';
  import { focusIfLost, rememberActionFocus } from '$lib/utils/focusIfLost';

  import { useServerScope } from '$lib/state/server/scope.svelte';
  import UnsavedChangesGuard from '$lib/components/UnsavedChangesGuard.svelte';
  import { useRoomGroupManagement } from './roomGroupManagementContext';
  import RoomGroupGeneralSettingsPanel from './RoomGroupGeneralSettingsPanel.svelte';
  const serverScope = useServerScope();
  const detail = useRoomGroupManagement();
  /** Each section exposes its current draft state directly to the navigation guard. */
  type SettingsSection = { hasChanges(): boolean };
  let generalSection = $state<SettingsSection>();
  let confirm = $state(false);
  let deleteHint = $state<HTMLParagraphElement>();
  let deleting = $state(false);
  let deleted = $state(false);
  const hasItems = $derived(!!detail.layout.items.length || !!detail.layout.archived.length);
  const blocked = $derived(
    detail.layout.loading ||
      detail.layout.loadingArchives ||
      !!detail.layout.error ||
      !!detail.layout.archiveError ||
      hasItems
  );
  // reactive-escape-hatch: announce when a live update invalidates an open confirmation and restore focus.
  $effect(() => {
    if (!confirm || !blocked || deleting) return;
    confirm = false;
    if (hasItems) toast.error(m('admin.layout.blocked'));
    void tick().then(() => focusIfLost(deleteHint));
  });
  async function remove() {
    if (blocked) return;
    const restoreFocus = rememberActionFocus();
    const href = detail.backHref;
    deleting = true;
    try {
      await serverScope.connection.getAPI(createAdminRoomLayoutAPI).deleteRoomGroup(detail.groupId);
      if (!serverScope.isCurrent()) return;
      deleted = true;
      confirm = false;
      toast.success(m('room.management.group_deleted'));
      await tick();
      // eslint-disable-next-line svelte/no-navigation-without-resolve -- resolved by the parent layout
      await goto(href);
    } catch (error) {
      toast.error(
        isConnectCode(error, Code.FailedPrecondition)
          ? m('admin.layout.blocked')
          : m('room.management.delete_group_failed', { error: errorMessage(error) })
      );
    } finally {
      deleting = false;
      await restoreFocus();
    }
  }
</script>

<UnsavedChangesGuard
  enabled={detail.canManageGroup && !deleted}
  hasChanges={() => generalSection?.hasChanges()}
/>

{#if detail.canManageGroup}
  {#key `${detail.group.id}:${detail.formRevision}`}
    <RoomGroupGeneralSettingsPanel
      bind:this={generalSection}
      group={detail.group}
      saving={detail.saving}
      onSave={detail.saveGeneralSettings}
    />
  {/key}
{/if}

<Panel title={m('room.management.delete_group')}>
  <p bind:this={deleteHint} tabindex="-1" class="mb-4 text-sm text-muted">
    {m('admin.layout.delete_hint')}
  </p>
  <Button
    disabled={blocked || detail.saving}
    variant="danger-secondary"
    onclick={() => (confirm = true)}>{m('room.management.delete_group')}</Button
  >
</Panel>
{#if confirm}<ConfirmDialog
    title={m('room.management.delete_group')}
    actionLabel={m('room.management.delete_group')}
    loading={deleting}
    onconfirm={remove}
    onclose={() => (confirm = false)}
    >{m('room.management.delete_group_prompt', { name: detail.group.name })}</ConfirmDialog
  >{/if}
