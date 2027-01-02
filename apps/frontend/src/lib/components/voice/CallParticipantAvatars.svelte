<!-- @component The overlapping participant avatars and overflow count for an active call. -->
<script lang="ts">
  import UserAvatar from '$lib/components/UserAvatar.svelte';
  import { m } from '$lib/i18n/messages';
  import {
    callParticipantAvatarUser,
    type CallRoomParticipant
  } from '$lib/state/servers/activeCallRooms';

  let {
    participants,
    layout
  }: {
    participants: readonly CallRoomParticipant[];
    /** Room navigation fits avatars to the sidebar width and follows live profile changes. */
    layout: 'roomList' | 'overview' | 'roomHeader';
  } = $props();

  const sidebar = $derived(layout === 'roomList');
  const limit = $derived(sidebar ? 4 : 3);
  const avatarClass = {
    roomList: 'size-5 shrink-0 items-center justify-center ring-1 ring-background',
    overview: 'ring-2 ring-surface',
    roomHeader: 'ring-2 ring-background'
  };
  const overflowClass = {
    roomList:
      'hidden h-5 min-w-5 shrink-0 items-center justify-center rounded-full bg-surface-emphasized px-1 text-[10px] leading-none font-medium text-muted ring-1 ring-background @min-[380px]:inline-flex',
    overview:
      'inline-flex h-5 min-w-5 items-center justify-center rounded-full bg-surface-emphasized px-1 text-xs text-muted ring-2 ring-surface',
    roomHeader: 'ms-2.5 text-xs'
  };
</script>

{#if !sidebar || participants.length}
  <span
    class={['shrink-0 items-center -space-x-1', sidebar ? 'hidden @min-[220px]:flex' : 'flex']}
    role={sidebar ? 'group' : 'img'}
    aria-label={sidebar
      ? m('room_list.call_participants', { count: participants.length })
      : m('chat.overview.call_participants_count', { count: participants.length })}
    data-testid={sidebar ? 'room-call-participants' : undefined}
  >
    {#each participants.slice(0, limit) as participant, i (participant.userId)}
      <span
        class={[
          'inline-flex rounded-full',
          avatarClass[layout],
          sidebar && i === 2 && 'hidden @min-[280px]:inline-flex',
          sidebar && i === 3 && 'hidden @min-[340px]:inline-flex'
        ]}
        aria-hidden={sidebar ? undefined : true}
        data-testid={sidebar ? 'room-call-participant-avatar' : undefined}
      >
        <UserAvatar
          user={callParticipantAvatarUser(participant)}
          size={layout === 'roomHeader' ? 'compact' : 'xs'}
          useLiveProfile={sidebar}
        />
      </span>
    {/each}
    {#if participants.length > limit}
      <span
        class={overflowClass[layout]}
        aria-hidden={sidebar ? undefined : true}
        data-testid={sidebar ? 'room-call-overflow' : undefined}
        >+{participants.length - limit}</span
      >
    {/if}
  </span>
{/if}
