<!-- @component Create or edit one sidebar link using the server’s write rules. -->
<script lang="ts">
  import { useRoomGroupManagement } from '../roomGroupManagementContext';
  import { Code, ConnectError } from '@connectrpc/connect';
  import {
    validateSidebarLink,
    MAX_SIDEBAR_LINK_LABEL_BYTES,
    MAX_SIDEBAR_LINK_URL_BYTES
  } from '@chatto/client/room/sidebarLink';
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
  let labelEdited = $state(false);
  let urlEdited = $state(false);
  let rejected = $state(false);
  const fields = $derived(validateSidebarLink(draft.label, normalizeSidebarLinkURL(draft.url)));

  const urlError = $derived.by(() => {
    if (fields.urlError === 'tooLong') {
      return m('room.management.link_max_bytes', { max: MAX_SIDEBAR_LINK_URL_BYTES });
    }
    if (fields.urlError) {
      return urlEdited || draft.url ? m('room.management.link_url_invalid') : undefined;
    }
    // Some server-valid hosts and ports cannot be opened by the sidebar.
    // Local paths start at the server origin, so the API path is ignored.
    if (!sidebarLinkTarget(fields.url, scope.connection.connectBaseUrl).valid) {
      return m('room.management.link_url_unsupported');
    }
    return undefined;
  });

  async function save() {
    saving = true;
    rejected = false;
    const input = { label: fields.label, url: fields.url };
    try {
      if (link) await api.updateSidebarLink({ ...input, linkId: link.id });
      else await api.createSidebarLink({ ...input, groupId });
      toast.success(m(link ? 'room.management.link_updated' : 'room.management.link_created'));
      onclose();
    } catch (error) {
      if (error instanceof ConnectError && error.code === Code.InvalidArgument) {
        rejected = true;
      } else {
        toast.error(m('room.management.save_link_failed', { error: errorMessage(error) }));
      }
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
  disabled={!!fields.labelError || !fields.url || !!urlError}
  error={rejected ? m('room.management.link_rejected') : undefined}
  loading={saving}
  onsubmit={save}
  {onclose}
>
  <TextInput
    id="sidebar-link-label"
    label={m('room.management.label')}
    bind:value={draft.label}
    disabled={saving}
    oninput={() => {
      labelEdited = true;
      rejected = false;
    }}
    error={fields.labelError === 'tooLong'
      ? m('room.management.link_max_bytes', { max: MAX_SIDEBAR_LINK_LABEL_BYTES })
      : labelEdited && fields.labelError
        ? m('ui.form.required')
        : undefined}
  />
  <TextInput
    id="sidebar-link-url"
    label={m('room.management.url')}
    bind:value={draft.url}
    disabled={saving}
    oninput={() => {
      urlEdited = true;
      rejected = false;
    }}
    error={urlError}
    placeholder={m('room.management.link_url_placeholder')}
  />
</FormDialog>
