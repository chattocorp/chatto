<!-- @component Story-only screen around the real appearance settings page. -->
<script lang="ts">
  import AppAppearanceSettings from '$lib/components/settings/AppAppearanceSettings.svelte';
  import ScreenFrame from './ScreenFrame.svelte';
  import ScreenSettingsNav from './ScreenSettingsNav.svelte';
</script>

<ScreenFrame>
  {#snippet sidebar()}<ScreenSettingsNav />{/snippet}
  <AppAppearanceSettings />
</ScreenFrame>
