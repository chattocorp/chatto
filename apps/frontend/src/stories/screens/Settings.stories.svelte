<script module lang="ts">
  import { defineMeta } from '@storybook/sveltekit';
  import AppAppearanceSettings from '$lib/components/settings/AppAppearanceSettings.svelte';
  import AppLanguageSettings from '$lib/components/settings/AppLanguageSettings.svelte';
  import AppComposerSettings from '$lib/components/settings/AppComposerSettings.svelte';
  import ShortcutSettings from '$lib/components/settings/ShortcutSettings.svelte';
  import AppExperimentsSettings from '$lib/components/settings/AppExperimentsSettings.svelte';
  import OverviewPage from '../../routes/chat/[serverId]/settings/overview/+page.svelte';
  import ProfilePage from '../../routes/chat/[serverId]/settings/profile/+page.svelte';
  import TimePage from '../../routes/chat/[serverId]/settings/time/+page.svelte';
  import NotificationsPage from '../../routes/chat/[serverId]/settings/notifications/+page.svelte';
  import VoicePage from '../../routes/chat/[serverId]/settings/voice/+page.svelte';
  import AccountScreen from './AccountScreen.svelte';
  import SettingsScreen from './SettingsScreen.svelte';
  import { mockRoute, waitForTextEditor } from './fixtures';

  const { Story } = defineMeta({
    title: 'Screens/Settings',
    parameters: { layout: 'fullscreen', docs: { story: { inline: false } } }
  });
</script>

<Story name="Account" beforeEach={mockRoute('/chat/[serverId]/settings/account')} asChild>
  <AccountScreen />
</Story>
<Story name="Overview" beforeEach={mockRoute('/chat/[serverId]/settings/overview')} asChild>
  <SettingsScreen name="overview"><OverviewPage /></SettingsScreen>
</Story>
<Story
  name="Profile"
  play={waitForTextEditor}
  beforeEach={mockRoute('/chat/[serverId]/settings/profile')}
  asChild
>
  <SettingsScreen name="profile"><ProfilePage /></SettingsScreen>
</Story>
<Story name="Time and region" beforeEach={mockRoute('/chat/[serverId]/settings/time')} asChild>
  <SettingsScreen name="time"><TimePage /></SettingsScreen>
</Story>
<Story
  name="Notification settings"
  beforeEach={mockRoute('/chat/[serverId]/settings/notifications')}
  asChild
>
  <SettingsScreen name="notifications"><NotificationsPage /></SettingsScreen>
</Story>
<Story name="Voice and video" beforeEach={mockRoute('/chat/[serverId]/settings/voice')} asChild>
  <SettingsScreen name="voice"><VoicePage /></SettingsScreen>
</Story>
<Story name="Appearance" beforeEach={mockRoute('/chat/[serverId]/settings/appearance')} asChild>
  <SettingsScreen name="appearance"><AppAppearanceSettings /></SettingsScreen>
</Story>
<Story name="Language" beforeEach={mockRoute('/chat/[serverId]/settings/language')} asChild>
  <SettingsScreen name="language"><AppLanguageSettings /></SettingsScreen>
</Story>
<Story name="Composer" beforeEach={mockRoute('/chat/[serverId]/settings/composer')} asChild>
  <SettingsScreen name="composer"><AppComposerSettings /></SettingsScreen>
</Story>
<Story
  name="Keyboard shortcuts"
  beforeEach={mockRoute('/chat/[serverId]/settings/shortcuts')}
  asChild
>
  <SettingsScreen name="shortcuts"><ShortcutSettings /></SettingsScreen>
</Story>
<Story name="Experiments" beforeEach={mockRoute('/chat/[serverId]/settings/experiments')} asChild>
  <SettingsScreen name="experiments"><AppExperimentsSettings /></SettingsScreen>
</Story>
