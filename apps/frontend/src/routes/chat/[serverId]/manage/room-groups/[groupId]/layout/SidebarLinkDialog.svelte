<!-- @component Create or edit one sidebar link using the same URL rules as navigation. -->
<script lang="ts">
  import { useRoomGroupManagement } from '../roomGroupManagementContext';
  import { serverRegistry } from '$lib/client';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { createAdminRoomLayoutAPI, type AdminSidebarLinkInfo } from '$lib/api/adminRoomLayout';
  import { normalizeSidebarLinkURL, sidebarLinkTarget } from '$lib/navigation/sidebarLinkTarget';
  import { m } from '$lib/i18n/messages';
  import { FormDialog } from '$lib/ui';
  import { TextInput } from '$lib/ui/form';
  import { toast } from '$lib/ui/toast';
  import { errorMessage } from '$lib/utils/errorMessage';
  let {
    groupId,
    link,
    onclose
  }: { groupId: string; link?: AdminSidebarLinkInfo; onclose: () => void } = $props();
  const scope = useServerScope();
  const { layout } = useRoomGroupManagement();
  const api = scope.connection.getAPI(createAdminRoomLayoutAPI);
  // Snapshot the initial fields once. A live layout refresh replaces the link object.
  function initialDraft() {
    return { label: link?.label ?? '', url: link?.url ?? '' };
  }
  const draft = $state(initialDraft());
  let saving = $state(false);
  const valid = $derived(
    sidebarLinkTarget(draft.url, serverRegistry.getServer(scope.serverId)?.url).valid
  );
  async function save() {
    saving = true;
    const input = { label: draft.label.trim(), url: normalizeSidebarLinkURL(draft.url) };
    try {
      if (link) await api.updateSidebarLink({ ...input, linkId: link.id });
      else await api.createSidebarLink({ ...input, groupId });
      toast.success(m(link ? 'room.management.link_updated' : 'room.management.link_created'));
      onclose();
    } catch (error) {
      toast.error(m('room.management.save_link_failed', { error: errorMessage(error) }));
    } finally {
      layout.refresh();
      saving = false;
    }
  }
</script>

<FormDialog
  visible
  title={link ? m('room.management.edit_link') : m('room.management.create_link')}
  size="sm"
  submitLabel={link ? m('common.save') : m('room.management.create_link')}
  submitIcon={link ? undefined : 'iconify icon-[uil--plus]'}
  disabled={!draft.label.trim() || !valid}
  loading={saving}
  onsubmit={save}
  {onclose}
>
  <TextInput id="sidebar-link-label" label={m('room.management.label')} bind:value={draft.label} />
  <TextInput
    id="sidebar-link-url"
    label={m('room.management.url')}
    bind:value={draft.url}
    placeholder={m('room.management.link_url_placeholder')}
  />
</FormDialog>
