<!-- @component Story-only settings navigation: the real sidebar with every page an owner can open. -->
<script lang="ts">
  import SettingsSidebar from '$lib/components/settings/SettingsSidebar.svelte';
  import { getAdminNavItems } from '$lib/components/chat/adminNav';
  import { getSettingsNavGroups } from '$lib/navigation/settingsNav';
  import { ownerPermissions } from './fixtures';

  const serverSegment = '-';
  const groups = getSettingsNavGroups({
    serverId: 'storybook',
    serverSegment,
    managementNavItems: getAdminNavItems({
      serverSegment,
      permissions: ownerPermissions,
      limitedFeatures: []
    })
  });
</script>

<SettingsSidebar
  overviewHref="/chat/-/settings/overview"
  subtitle="Local Development"
  backHref="/chat/-"
  {groups}
/>
