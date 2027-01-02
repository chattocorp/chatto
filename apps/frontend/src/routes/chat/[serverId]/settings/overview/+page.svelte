<script lang="ts">
  import SettingsOverview from '$lib/components/settings/SettingsOverview.svelte';
  import { useSettingsManagementNav } from '$lib/navigation/settingsManagementNav';
  import { serverIdToSegment } from '$lib/navigation';
  import { getSettingsNavGroups, type SettingsNavItem } from '$lib/navigation/settingsNav';
  import { useServerScope } from '$lib/state/servers/scope.svelte';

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

<SettingsOverview {groups} showShieldNotice={privilegedMode?.available && !privilegedMode.active} />
