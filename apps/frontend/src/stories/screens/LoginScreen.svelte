<!-- @component Story-only screen around the real sign-in page. -->
<script lang="ts">
  import type { PublicAuthProvider, PublicServerInfo } from '@chatto/client/api/server';
  import { setAuthServerInfo } from '$lib/components/authServerInfo';
  import LoginPage from '../../routes/login/+page.svelte';
  import ScreenFrame from './ScreenFrame.svelte';

  let { providers = [] }: { providers?: PublicAuthProvider[] } = $props();

  const serverInfo = $derived<PublicServerInfo>({
    name: 'Local Development',
    version: '0.6.0',
    authorizeUrl: '/oauth/authorize',
    directRegistrationEnabled: true,
    directLoginEnabled: true,
    accountCreationPolicy: 'open',
    welcomeMessage:
      '## Welcome\n\nThis is where the team plans, reviews, and ships. Say hello in **#general**.',
    description: null,
    iconUrl: null,
    bannerUrl: null,
    authProviders: providers
  });

  setAuthServerInfo(() => serverInfo);
</script>

<ScreenFrame>
  <LoginPage
    data={{
      user: null,
      serverInfo,
      serverInfoLoaded: true,
      redirectUrl: '/',
      loginErrorCode: '',
      passwordResetSuccess: false
    }}
  />
</ScreenFrame>
