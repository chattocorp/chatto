<script lang="ts">
  import { canActivatePrivilegedMode } from '@chatto/client/api/viewer';
  import SettingsOverview from '$lib/components/settings/SettingsOverview.svelte';
  import { useSettingsManagementNav } from '$lib/navigation/settingsManagementNav';
  import { serverIdToSegment } from '$lib/navigation';
  import { getSettingsNavGroups, type SettingsNavItem } from '$lib/navigation/settingsNav';
  import { useServerScope } from '$lib/state/server/scope.svelte';

  const scope = useServerScope();
  const managementItems = useSettingsManagementNav();
  const serverSegment = serverIdToSegment(scope.serverId);
  const groups = $derived(
    getSettingsNavGroups({
      serverId: scope.serverId,
      serverSegment,
      managementNavItems: managementItems().map((item): SettingsNavItem =>
        item.feature
          ? { ...item, serverMaturity: scope.store.serverInfo.featureMaturity(item.feature) }
          : item
      )
    })
  );
  const privilegedMode = $derived(scope.store.projection.viewer?.privilegedMode);
</script>

<SettingsOverview
  {groups}
  showShieldNotice={canActivatePrivilegedMode(privilegedMode) && !privilegedMode?.active}
/>
