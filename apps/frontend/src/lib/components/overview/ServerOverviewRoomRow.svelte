<!--
@component

One room or conversation with activity on the server Overview. The link opens
the room and shows an unread dot when there are no notifications. Each badge
opens the newest notification of its level, as in the sidebar.
-->
<script lang="ts">
  import type { Snippet } from 'svelte';
  import type { NotificationAttentionLevel } from '@chatto/client/api/notifications';
  import { m } from '$lib/i18n/messages';
  import { UnreadDot } from '$lib/ui';
  import RoomAttentionBadges from './RoomAttentionBadges.svelte';

  let {
    roomId,
    href,
    isDM = false,
    unread,
    importantCount,
    otherCount,
    onopennotification,
    children
  }: {
    roomId: string;
    /** Already-resolved path of the room. */
    href: string;
    isDM?: boolean;
    /** Whether the room has unread messages. */
    unread: boolean;
    importantCount: number;
    otherCount: number;
    /** Open the newest notification of the room at an attention level. */
    onopennotification: (roomId: string, attentionLevel: NotificationAttentionLevel) => void;
    /** Room name and its leading icon or avatars. */
    children: Snippet;
  } = $props();
</script>

<li class="flex min-w-0 items-center gap-1 selectable-list-item pe-2">
  <!-- eslint-disable-next-line svelte/no-navigation-without-resolve -- href is already resolved by the caller -->
  <a class="flex min-w-0 flex-1 items-center gap-2 py-1.5 ps-4" {href}>
    {@render children()}
    {#if unread && importantCount === 0 && otherCount === 0}
      <!-- The badge buttons' 24 px slot, so dots and badges share a centre line. -->
      <span class="flex size-6 shrink-0 items-center justify-center">
        <UnreadDot color="neutral" />
      </span>
      <span class="sr-only">{m('chat.overview.catch_up_unread')}</span>
    {/if}
  </a>
  <RoomAttentionBadges {roomId} {isDM} {importantCount} {otherCount} onopen={onopennotification} />
</li>
