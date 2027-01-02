<!--
@component

Story-only server page. It supplies a fake server scope to a real route page
and shows the page in the application shell. The page runs its own queries, and
the `api` or `routes` fixtures answer them, so nothing reaches a server.
-->
<script lang="ts">
  import { untrack, type Snippet } from 'svelte';
  import ServerScopeProvider from '$lib/state/servers/ServerScopeProvider.svelte';
  import { provideAppUiState } from '$lib/state/appUi.svelte';
  import {
    createTestServerScope,
    type TestServerScopeOptions
  } from '$lib/test-utils/serverScope.svelte';
  import { people } from './fixtures';
  import ScreenFrame from './ScreenFrame.svelte';
  import ScreenRoomNav from './ScreenRoomNav.svelte';
  import ScreenSettingsNav from './ScreenSettingsNav.svelte';

  let {
    name,
    page,
    scope = {},
    children
  }: {
    /** Unique screen name. It keeps the query caches of the screens apart. */
    name: string;
    /** Selected page of the room navigation. Omit it to show the settings navigation. */
    page?: string;
    /** Server data for the page. */
    scope?: TestServerScopeOptions;
    children: Snippet;
  } = $props();

  provideAppUiState();
  // reactive-escape-hatch: a scope never changes while its page is mounted
  const server = untrack(() =>
    createTestServerScope({
      serverId: 'storybook',
      queryScope: `storybook-${name}`,
      viewer: people.alice,
      ...scope
    })
  );
</script>

<ScreenFrame>
  {#snippet sidebar()}
    {#if page}<ScreenRoomNav current={page} />{:else}<ScreenSettingsNav />{/if}
  {/snippet}
  <ServerScopeProvider {...server.scope}>{@render children()}</ServerScopeProvider>
</ScreenFrame>
