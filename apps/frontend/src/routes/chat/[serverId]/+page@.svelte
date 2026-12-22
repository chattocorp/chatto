<!-- @component A new destination owns its consent state and discovery request. -->
<script lang="ts">
  import { canAddServers } from '$lib/serverCatalogue';
  import { m } from '$lib/i18n/messages';
  import { CenteredPage, PageTitle } from '$lib/ui';
  import ServerHandoffCard from './ServerHandoffCard.svelte';
  import type { PageProps } from './$types';

  let { data }: PageProps = $props();
</script>

<PageTitle
  title={canAddServers() ? m('chat.server_gutter.add_server') : m('add_server.unavailable_here')}
/>
<CenteredPage>
  {#key data.origin}
    <ServerHandoffCard origin={data.origin} />
  {/key}
</CenteredPage>
