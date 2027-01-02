<script lang="ts">
  import { createUserAPI } from '@chatto/client/api/users';
  import { m } from '$lib/i18n/messages';
  import { useServerScope } from '$lib/state/servers/scope.svelte';
  import { PageTitle, PaneContent, PaneHeader } from '$lib/ui';
  import AvatarSettings from '../AvatarSettings.svelte';
  import ProfileDetailsSettings from '../ProfileDetailsSettings.svelte';
  import UnsavedChangesGuard from '$lib/components/UnsavedChangesGuard.svelte';
  import SettingsColumns from '$lib/components/settings/SettingsColumns.svelte';

  const serverScope = useServerScope();
  let profileDetails = $state<ProfileDetailsSettings>();
</script>

<PageTitle title={m('settings.nav.profile')} />

<!-- The end of the session removes this page. Unsaved edits must not stop that. -->
<UnsavedChangesGuard
  enabled={!!serverScope.store.currentUser.user}
  hasChanges={() => profileDetails?.hasChanges()}
/>

<div class="pane-page">
  <PaneHeader
    title={m('settings.nav.profile')}
    subtitle={m('settings.overview.descriptions.profile')}
  />

  <PaneContent>
    <SettingsColumns>
      {#snippet start()}
        <AvatarSettings />
      {/snippet}
      {#snippet end()}
        <ProfileDetailsSettings
          bind:this={profileDetails}
          getUserAPI={() => serverScope.connection.getAPI(createUserAPI)}
        />
      {/snippet}
    </SettingsColumns>
  </PaneContent>
</div>
