<script module lang="ts">
  import { defineMeta } from '@storybook/sveltekit';
  import RoomsPage from '../../routes/chat/[serverId]/manage/rooms/+page.svelte';
  import GeneralPage from '../../routes/chat/[serverId]/manage/server/general/+page.svelte';
  import RegistrationPage from '../../routes/chat/[serverId]/manage/server/registration/+page.svelte';
  import InvitesPage from '../../routes/chat/[serverId]/manage/server/invites/+page.svelte';
  import BotsPage from '../../routes/chat/[serverId]/manage/server/bots/+page.svelte';
  import PermissionsPage from '../../routes/chat/[serverId]/manage/server/permissions/+page.svelte';
  import SecurityPage from '../../routes/chat/[serverId]/manage/server/security/+page.svelte';
  import ModerationPage from '../../routes/chat/[serverId]/manage/server/moderation/+page.svelte';
  import JobsPage from '../../routes/chat/[serverId]/manage/server/jobs/+page.svelte';
  import EventLogPage from '../../routes/chat/[serverId]/manage/server/event-log/+page.svelte';
  import MembersScreen from './MembersScreen.svelte';
  import RolesScreen from './RolesScreen.svelte';
  import SettingsScreen from './SettingsScreen.svelte';
  import SystemScreen from './SystemScreen.svelte';
  import { mockRoute, waitForTextEditor } from './fixtures';

  const { Story } = defineMeta({
    title: 'Screens/Administration',
    parameters: { layout: 'fullscreen', docs: { story: { inline: false } } }
  });
</script>

<Story name="Members" beforeEach={mockRoute('/chat/[serverId]/manage/server/members')} asChild>
  <MembersScreen />
</Story>
<Story name="Roles" beforeEach={mockRoute('/chat/[serverId]/manage/server/roles')} asChild>
  <RolesScreen />
</Story>
<Story name="System" beforeEach={mockRoute('/chat/[serverId]/manage/server/system')} asChild>
  <SystemScreen />
</Story>
<Story name="Rooms" beforeEach={mockRoute('/chat/[serverId]/manage/rooms')} asChild>
  <SettingsScreen name="rooms"><RoomsPage /></SettingsScreen>
</Story>
<Story
  name="General"
  play={waitForTextEditor}
  beforeEach={mockRoute('/chat/[serverId]/manage/server/general')}
  asChild
>
  <SettingsScreen name="general"><GeneralPage /></SettingsScreen>
</Story>
<Story
  name="Registration"
  beforeEach={mockRoute('/chat/[serverId]/manage/server/registration')}
  asChild
>
  <SettingsScreen name="registration"><RegistrationPage /></SettingsScreen>
</Story>
<Story name="Invites" beforeEach={mockRoute('/chat/[serverId]/manage/server/invites')} asChild>
  <SettingsScreen name="invites"><InvitesPage /></SettingsScreen>
</Story>
<Story name="Bots" beforeEach={mockRoute('/chat/[serverId]/manage/server/bots')} asChild>
  <SettingsScreen name="bots"><BotsPage /></SettingsScreen>
</Story>
<Story
  name="Permissions"
  beforeEach={mockRoute('/chat/[serverId]/manage/server/permissions')}
  asChild
>
  <SettingsScreen name="permissions"><PermissionsPage /></SettingsScreen>
</Story>
<Story name="Security" beforeEach={mockRoute('/chat/[serverId]/manage/server/security')} asChild>
  <SettingsScreen name="security"><SecurityPage /></SettingsScreen>
</Story>
<Story
  name="Moderation"
  beforeEach={mockRoute('/chat/[serverId]/manage/server/moderation')}
  asChild
>
  <SettingsScreen name="moderation"><ModerationPage /></SettingsScreen>
</Story>
<Story name="Jobs" beforeEach={mockRoute('/chat/[serverId]/manage/server/jobs')} asChild>
  <SettingsScreen name="jobs"><JobsPage /></SettingsScreen>
</Story>
<Story name="Event log" beforeEach={mockRoute('/chat/[serverId]/manage/server/event-log')} asChild>
  <SettingsScreen name="event-log"><EventLogPage /></SettingsScreen>
</Story>
