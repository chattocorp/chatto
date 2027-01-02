<script lang="ts">
  import { serverIdToSegment } from '$lib/navigation';
  import { adminRoomLayout } from '$lib/query/adminRoomLayout.svelte';
  import { useServerScope } from '$lib/state/servers/scope.svelte';
  import { PageTitle } from '$lib/ui';
  import AdminRoomLayoutEditor from './AdminRoomLayoutEditor.svelte';
  import { m } from '$lib/i18n/messages';

  const serverScope = useServerScope();
  const activeServerId = serverScope.serverId;
  const serverSegment = $derived(serverIdToSegment(activeServerId));
  const stores = serverScope.store;
  const layout = adminRoomLayout(serverScope);
</script>

<PageTitle
  title={m('admin.common.server_admin_page_title', { title: m('chat.management_nav.rooms') })}
/>

<AdminRoomLayoutEditor
  canSave={() => serverScope.isCurrent() && stores.permissions.canManageRooms}
  {layout}
  {serverSegment}
/>
