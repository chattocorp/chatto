<script lang="ts">
  import { onDestroy, untrack, type Snippet } from 'svelte';
  import type { ServerConnection } from '@chatto/client/server/serverConnection';
  import { provideServerScope } from './scope.svelte';
  import type { ServerStateStore } from '@chatto/client/server/store';
  import { provideUserProfiles } from '$lib/state/userProfiles.svelte';

  let {
    serverId,
    connection,
    store,
    children
  }: {
    serverId: string;
    connection: ServerConnection;
    store: ServerStateStore;
    children: Snippet;
  } = $props();

  import { provideEmojiUpload } from '$lib/components/emojiUpload';
  import EmojiUploadDialog from '$lib/components/EmojiUploadDialog.svelte';
  let uploading = $state(false);
  provideEmojiUpload(() => (uploading = true));
  let current = true;
  onDestroy(() => {
    current = false;
  });

  // This provider is remounted by the keyed route layout. The snapshot keeps
  // pending work from an old subtree attached to its original server, while
  // isCurrent() lets continuations suppress UI effects after that teardown.
  const snapshot = untrack(() => ({ serverId, connection, store }));
  provideUserProfiles(() => snapshot.store.projection.users);
  provideServerScope({
    ...snapshot,
    isCurrent: () => current
  });
</script>

{@render children()}
{#if uploading}<EmojiUploadDialog onclose={() => (uploading = false)} />{/if}
