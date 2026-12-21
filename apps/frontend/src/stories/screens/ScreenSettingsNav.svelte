<!-- @component Story-only settings navigation with the real sidebar and its management group. -->
<script lang="ts">
  import SettingsSidebar from '$lib/components/settings/SettingsSidebar.svelte';
  import { getSettingsNavGroups } from '$lib/navigation/settingsNav';

  const groups = getSettingsNavGroups({
    serverId: 'storybook',
    serverSegment: 'storybook',
    managementNavItems: [
      { href: '/storybook/general', label: 'General', icon: 'iconify icon-[uil--setting]' },
      { href: '/storybook/members', label: 'Members', icon: 'iconify icon-[uil--users-alt]' },
      { href: '/storybook/rooms', label: 'Rooms', icon: 'iconify icon-[uil--comments]' }
    ]
  });
</script>

<SettingsSidebar
  overviewHref="/storybook/overview"
  subtitle="Local Development"
  backHref="/storybook/back"
  {groups}
/>
