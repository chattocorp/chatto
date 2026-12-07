<!--
@component
Headless reader of a Forum room's topic list. Mount it while the top of the
list is visible and the viewer is signed in. It registers the room as a
visible reading surface and, while the window is focused, marks the room read
up to the newest topic. This is the "present at latest" rule of the chat
timeline (FDR-070). Replies stay unread in their topics until the viewer
opens them.
-->
<script lang="ts">
  import { createReadStateAPI } from '@chatto/client/api/readState';
  import { useProjectionEvent } from '$lib/hooks';
  import { useUnreadMarker } from '$lib/hooks/useUnreadMarker.svelte';
  import { appState } from '$lib/state/globals.svelte';
  import ReadViewRegistration from '$lib/state/server/ReadViewRegistration.svelte';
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

  // The shared hook reads on entry and when the window comes back to the
  // foreground. It reads, and retries, only while the window is focused.
  // Such a read waits until the room is unread and has a topic.
  const unread = useUnreadMarker(() => roomId, {
    markAsRead: async (targetRoomId, upToEventId, signal) => {
      const optimistic = ui.roomUnread.beginOptimisticRead(targetRoomId);
      try {
        const result = await scope.connection
          .getAPI(createReadStateAPI)
          .markRoomAsRead({ roomId: targetRoomId, upToEventId }, { signal });
        optimistic.commit();
        return result;
      } catch (error) {
        optimistic.rollback();
        throw error;
      }
    },
    // The topic list shows no unread separator.
    markerWindowFromReadResult: () => null,
    getMarkerEvents: () => [],
    canMarkAsRead: () => scope.store.isAuthenticated && appState.isPresent,
    onMarkAsReadError: (error) => console.error('Failed to mark the forum room as read:', error),
    getLifecycleUpToEventId: () => (ui.roomUnread.roomIsUnread(roomId) && newestTopicId) || null
  });

  // A new topic from another member that arrives while the viewer is present
  // is the newest topic. The viewer's own topics do not make the room unread.
  useProjectionEvent((projectionEvent) => {
    const event = projectionEvent.event;
    const posted = event?.event;
    if (posted?.case !== 'messagePosted' || posted.value.roomId !== roomId) return;
    if (posted.value.threadRootEventId || !event?.id) return;
    if (event.actorId === scope.store.viewerId) return;
    void unread.markAsRead(roomId, event.id);
  });
</script>

<!-- The visible top of the list is a reading surface of the room. -->
<ReadViewRegistration {roomId} />
