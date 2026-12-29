<script lang="ts">
  import {
    AccountDeletionAvailability,
    accountDeletionAvailabilityWithFallback
  } from '@chatto/client/api/actionAvailability';
  import { queryClient } from '$lib/query/queryClient';
  import { settingsQueryKeys } from '$lib/query/settings';
  import AccountName from '$lib/components/users/AccountName.svelte';
  import { createAccountAPI } from '@chatto/client/api/account';
  import { DetailItem, DetailList, PageTitle, PaneContent, PaneHeader, Panel } from '$lib/ui';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { m } from '$lib/i18n/messages';
  import DeleteAccountSection from './DeleteAccountSection.svelte';
  import ExternalIdentitySettings from './ExternalIdentitySettings.svelte';
  import PersonalKeys from './PersonalKeys.svelte';
  import PasswordSettings from './PasswordSettings.svelte';
  import VerifiedEmailSettings from './VerifiedEmailSettings.svelte';
  import SettingsColumns from '$lib/components/settings/SettingsColumns.svelte';

  const serverScope = useServerScope();
  const currentUser = $derived(serverScope.store.currentUser);

  function accountAPI() {
    return serverScope.connection.getAPI(createAccountAPI);
  }
</script>

<PageTitle title={m('settings.nav.account')} />

<div class="pane-page">
  <PaneHeader
    title={m('settings.nav.account')}
    subtitle={m('settings.overview.descriptions.account')}
  />

  <PaneContent>
    <SettingsColumns>
      {#snippet start()}
        <Panel title={m('settings.account.info_title')} icon="iconify icon-[uil--info-circle]">
          <DetailList>
            <DetailItem label={m('common.user_id')} mono>{serverScope.store.accountId}</DetailItem>
            <DetailItem label={m('settings.account.username')} mono>
              {currentUser.user?.login}
            </DetailItem>
            <DetailItem label={m('settings.account.display_name')}>
              <AccountName name={currentUser.user?.displayName ?? ''} identity={currentUser.user} />
            </DetailItem>
          </DetailList>
        </Panel>
        {#key serverScope.store.accountId ?? ''}
          <VerifiedEmailSettings />
        {/key}
        <ExternalIdentitySettings {currentUser} />
      {/snippet}
      {#snippet end()}
        <PasswordSettings
          {currentUser}
          directLoginEnabled={serverScope.store.serverInfo.directLoginEnabled}
          getAccountAPI={accountAPI}
          onPasswordChanged={serverScope.store.serverInfo.supportsApiKeys
            ? () =>
                queryClient.invalidateQueries({
                  queryKey: settingsQueryKeys.personalApiKeys(
                    serverScope,
                    serverScope.store.accountId ?? ''
                  )
                })
            : undefined}
          onPasswordSet={() =>
            queryClient.invalidateQueries({
              queryKey: settingsQueryKeys.externalIdentities(
                serverScope,
                serverScope.store.accountId ?? ''
              )
            })}
        />
        {#if serverScope.store.serverInfo.supportsApiKeys && serverScope.store.accountId}
          {#key serverScope.store.accountId}
            <PersonalKeys userId={serverScope.store.accountId} />
          {/key}
        {/if}
        <DeleteAccountSection
          days={currentUser.user?.deletionGraceDays ?? 0}
          canDeleteAccount={accountDeletionAvailabilityWithFallback(
            currentUser.user?.actions?.deleteAccount,
            currentUser.user?.viewerCanDeleteAccount ?? false
          ) === AccountDeletionAvailability.ALLOWED}
          getAccountAPI={accountAPI}
        />
      {/snippet}
    </SettingsColumns>
  </PaneContent>
</div>
