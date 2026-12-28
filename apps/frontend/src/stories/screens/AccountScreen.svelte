<!-- @component Story-only screen around the real account settings page. -->
<script lang="ts">
  import { DisconnectEligibility } from '@chatto/api-types/api/v1/external_identities_pb';
  import type { AccountAPI } from '@chatto/client/api/account';
  import type { ExternalIdentityList } from '$lib/api/externalIdentities';
  import AccountPage from '../../routes/chat/[serverId]/settings/account/+page.svelte';
  import { people } from './fixtures';
  import ServerScreen from './ServerScreen.svelte';

  const identities: ExternalIdentityList = {
    providers: ['GitHub', 'GitLab'].map((label) => ({
      id: label.toLowerCase(),
      type: label.toLowerCase(),
      label,
      loginUrl: '#login',
      linkUrl: '#link',
      linked: label === 'GitHub',
      linkedIdentitySubjectHash: label === 'GitHub' ? 'example-hash' : null,
      reverificationAvailable: false
    })),
    linkedIdentities: [
      {
        providerId: 'github',
        providerType: 'github',
        providerLabel: 'GitHub',
        subjectHash: 'example-hash',
        disconnectEligibility: DisconnectEligibility.ALLOWED,
        accountLabel: null
      }
    ]
  };
  const api: Pick<AccountAPI, 'listVerifiedEmails'> & { list(): Promise<ExternalIdentityList> } = {
    list: async () => identities,
    listVerifiedEmails: async () => [
      { email: 'alice@example.com', verifiedAt: '2026-01-12T10:00:00Z', primary: true },
      { email: 'winter@example.com', verifiedAt: '2026-06-03T08:30:00Z', primary: false }
    ]
  };
</script>

<ServerScreen
  name="account"
  scope={{ api, viewer: { ...people.alice, hasPassword: true, viewerCanDeleteAccount: true } }}
>
  <AccountPage />
</ServerScreen>
