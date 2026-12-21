<!-- @component Create or edit one sidebar link using the same URL rules as navigation. -->
<script lang="ts">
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
  const api = scope.connection.getAPI(createAdminRoomLayoutAPI);
  let label = $derived(link?.label ?? '');
  let url = $derived(link?.url ?? '');
  let saving = $state(false);
  const valid = $derived(
    sidebarLinkTarget(url, serverRegistry.getServer(scope.serverId)?.url).valid
  );
  async function save() {
    saving = true;
    const input = { label: label.trim(), url: normalizeSidebarLinkURL(url) };
    try {
      if (link) await api.updateSidebarLink({ ...input, linkId: link.id });
      else await api.createSidebarLink({ ...input, groupId });
      toast.success(m(link ? 'room.management.link_updated' : 'room.management.link_created'));
      onclose();
    } catch (error) {
      toast.error(m('room.management.save_link_failed', { error: errorMessage(error) }));
    } finally {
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
  disabled={!label.trim() || !valid}
  loading={saving}
  onsubmit={save}
  {onclose}
>
  <TextInput id="sidebar-link-label" label={m('room.management.label')} bind:value={label} />
  <TextInput
    id="sidebar-link-url"
    label={m('room.management.url')}
    bind:value={url}
    placeholder={m('room.management.link_url_placeholder')}
  />
</FormDialog>
