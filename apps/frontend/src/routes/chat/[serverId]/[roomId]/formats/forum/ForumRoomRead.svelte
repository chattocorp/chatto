<!--
@component
Headless reader of a Forum room's topic list. Mount it while the top of the
list is visible. It registers the room as a visible reading surface and, while
the window is focused, marks the room read up to the newest topic. This is the
"present at latest" rule of the chat timeline (FDR-070). Replies stay unread
in their topics until the viewer opens them.
-->
<script lang="ts">
  import { untrack } from 'svelte';
  import { createReadStateAPI } from '@chatto/client/api/readState';
  import { appState } from '$lib/state/globals.svelte';
  import { serverUi } from '$lib/state/server/serverUi';
  import { useServerScope } from '$lib/state/server/scope.svelte';

  let {
    roomId,
    newestTopicId
  }: {
    roomId: string;
    /** The newest topic by creation, or null while the list is empty. */
    newestTopicId: string | null;
  } = $props();

  const scope = useServerScope();
  const ui = serverUi(scope.store);
  let inFlight = false;
  // A failed read does not repeat for the same topic until it changes.
  let failedTopicId: string | null = null;

  $effect(() => {
    if (!scope.store.currentUser.user) return;
    return ui.readViews.register({ roomId });
  });

  $effect(() => {
    const unread = ui.roomUnread.roomIsUnread(roomId);
    const topicId = newestTopicId;
    if (!unread || !appState.isPresent || !topicId) return;
    untrack(() => void markRead(roomId, topicId));
  });

  async function markRead(targetRoomId: string, topicId: string): Promise<void> {
    if (inFlight || failedTopicId === topicId || !scope.store.isAuthenticated) return;
    inFlight = true;
    const optimistic = ui.roomUnread.beginOptimisticRead(targetRoomId);
    try {
      await scope.connection
        .getAPI(createReadStateAPI)
        .markRoomAsRead({ roomId: targetRoomId, upToEventId: topicId });
      optimistic.commit();
      failedTopicId = null;
    } catch (error) {
      failedTopicId = topicId;
      optimistic.rollback();
      console.error('Failed to mark the forum room as read:', error);
    } finally {
      inFlight = false;
    }
  }
</script>
