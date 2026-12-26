<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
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
  import { routeParameters, waitForTextEditor } from './fixtures';

  const { Story } = defineMeta({
    title: 'Screens/Administration',
    parameters: { layout: 'fullscreen' }
  });
</script>

<Story
  name="Members"
  parameters={routeParameters('/chat/[serverId]/manage/server/members')}
  asChild
>
  <MembersScreen />
</Story>
<Story name="Roles" parameters={routeParameters('/chat/[serverId]/manage/server/roles')} asChild>
  <RolesScreen />
</Story>
<Story name="System" parameters={routeParameters('/chat/[serverId]/manage/server/system')} asChild>
  <SystemScreen />
</Story>
<Story
  name="System resources"
  parameters={routeParameters('/chat/[serverId]/manage/server/system/resources')}
  asChild
>
  <SystemScreen section="resources" />
</Story>
<Story
  name="System diagnostics"
  parameters={routeParameters('/chat/[serverId]/manage/server/system/diagnostics')}
  asChild
>
  <SystemScreen section="diagnostics" />
</Story>
<Story name="Rooms" parameters={routeParameters('/chat/[serverId]/manage/rooms')} asChild>
  <SettingsScreen name="rooms"><RoomsPage /></SettingsScreen>
</Story>
<Story
  name="General"
  play={waitForTextEditor}
  parameters={routeParameters('/chat/[serverId]/manage/server/general')}
  asChild
>
  <SettingsScreen name="general"><GeneralPage /></SettingsScreen>
</Story>
<Story
  name="Registration"
  parameters={routeParameters('/chat/[serverId]/manage/server/registration')}
  asChild
>
  <SettingsScreen name="registration"><RegistrationPage /></SettingsScreen>
</Story>
<Story
  name="Invites"
  parameters={routeParameters('/chat/[serverId]/manage/server/invites')}
  asChild
>
  <SettingsScreen name="invites"><InvitesPage /></SettingsScreen>
</Story>
<Story name="Bots" parameters={routeParameters('/chat/[serverId]/manage/server/bots')} asChild>
  <SettingsScreen name="bots"><BotsPage /></SettingsScreen>
</Story>
<Story
  name="Permissions"
  parameters={routeParameters('/chat/[serverId]/manage/server/permissions')}
  asChild
>
  <SettingsScreen name="permissions"><PermissionsPage /></SettingsScreen>
</Story>
<Story
  name="Security"
  parameters={routeParameters('/chat/[serverId]/manage/server/security')}
  asChild
>
  <SettingsScreen name="security"><SecurityPage /></SettingsScreen>
</Story>
<Story
  name="Moderation"
  parameters={routeParameters('/chat/[serverId]/manage/server/moderation')}
  asChild
>
  <SettingsScreen name="moderation"><ModerationPage /></SettingsScreen>
</Story>
<Story name="Jobs" parameters={routeParameters('/chat/[serverId]/manage/server/jobs')} asChild>
  <SettingsScreen name="jobs"><JobsPage /></SettingsScreen>
</Story>
<Story
  name="Event log"
  parameters={routeParameters('/chat/[serverId]/manage/server/event-log')}
  asChild
>
  <SettingsScreen name="event-log"><EventLogPage /></SettingsScreen>
</Story>
