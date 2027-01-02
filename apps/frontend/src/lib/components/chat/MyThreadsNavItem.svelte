<!-- @component The Threads sidebar link counts unread message notifications in followed threads. -->
<script lang="ts">
  import { onMount } from 'svelte';
  import { NotificationThreadFollows } from '@chatto/client/server/notificationThreadFollows';
  import { resolve } from '$app/paths';
  import { serverUi } from '$lib/state/servers/serverUi';
  import { serverIdToSegment } from '$lib/navigation';
  import { useServerScope } from '$lib/state/servers/scope.svelte';
  import {
    isNewMessageNotification,
    notificationTarget
  } from '@chatto/client/server/notifications';
  import { NotificationAttentionLevel } from '@chatto/client/api/notifications';
  import { NotificationBadge } from '$lib/ui';
  import { m } from '$lib/i18n/messages';

  let { active }: { active: boolean } = $props();

  const serverScope = useServerScope();
  const serverId = serverScope.serverId;
  const follows = new NotificationThreadFollows(serverScope.store);
  onMount(() => follows.connect());
  const candidates = $derived(
    serverUi(serverScope.store).attention.occurrences.flatMap((notification) => {
      if (!isNewMessageNotification(notification)) return [];
      const { roomId, threadRootId } = notificationTarget(notification);
      if (!roomId || !threadRootId) return [];
      const following = serverScope.store.loadedThreadFollowState(roomId, threadRootId);
      return [{ roomId, threadRootId, following, attentionLevel: notification.attentionLevel }];
    })
  );
  // reactive-escape-hatch: Start and retire follow lookups as notification targets enter or leave the badge.
  $effect(() => follows.sync(candidates.filter(({ following }) => following === null)));
  const threadNotifications = $derived(
    candidates.filter(
      ({ roomId, threadRootId, following }) => following ?? follows.follows(roomId, threadRootId)
    )
  );
  const notificationCount = $derived(threadNotifications.length);

  const hasImportantAttention = $derived(
    threadNotifications.some(
      (notification) => notification.attentionLevel === NotificationAttentionLevel.IMPORTANT
    )
  );
</script>

<a
  href={resolve('/chat/[serverId]/threads', { serverId: serverIdToSegment(serverId) })}
  aria-current={active ? 'page' : undefined}
  class="sidebar-item"
>
  <span aria-hidden="true" class="iconify sidebar-icon icon-[uil--comment-alt-lines]"></span>
  {m('chat.threads.title')}
  {#if notificationCount > 0}
    <NotificationBadge
      class="ms-auto"
      count={notificationCount}
      color={hasImportantAttention ? 'warning' : 'ambient'}
      testid="my-threads-notification-badge"
    />
    <span class="sr-only"
      >{m('chat.threads.notifications_count', { count: notificationCount })}</span
    >
  {/if}
</a>
