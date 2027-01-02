<!-- @component The first five rooms to discover, with a permanent link to the full directory. -->
<script lang="ts">
  import { resolve } from '$app/paths';
  import { SvelteMap } from 'svelte/reactivity';
  import { m } from '$lib/i18n/messages';
  import { getLocale } from '$lib/i18n/runtime';
  import RoomDirectoryRow from '$lib/RoomDirectoryRow.svelte';
  import { ROOMS_TO_JOIN_LIMIT, roomsToJoin } from '$lib/serverOverview';
  import type { ActiveCallRoomsState } from '$lib/state/servers/activeCallRooms';
  import type { RoomDirectoryStore } from '$lib/state/servers/roomDirectory';
  import { LoadingDots, Panel } from '$lib/ui';
  import { Button } from '$lib/ui/form';

  let {
    directory,
    serverSegment,
    activeCallRooms
  }: {
    directory: RoomDirectoryStore;
    serverSegment: string;
    activeCallRooms?: Pick<ActiveCallRoomsState, 'has'>;
  } = $props();

  let showAllLink = $state<HTMLButtonElement | HTMLAnchorElement>();

  // isJoined includes justJoinedIds, but the projection clears that overlay on
  // acknowledgement. Keep only positions for this visit, never copies of rooms.
  const positions = new SvelteMap<string, number>();
  const rooms = $derived(directory.allRooms.filter((room) => !room.archived));
  const candidates = $derived(
    rooms.filter(
      (room) =>
        !room.isUniversal &&
        !directory.isJoined(room.id) &&
        (room.viewerInvitation || room.viewerCanJoinRoom)
    )
  );

  const preview = $derived.by(() => {
    const joined = rooms
      .filter((room) => positions.has(room.id) && directory.isJoined(room.id))
      .sort((a, b) => positions.get(a.id)! - positions.get(b.id)!);
    // Held rooms still occupy their new-room places. Rank them before
    // pinning them so a join cannot promote another room under the pointer.
    const rows = roomsToJoin([...candidates, ...joined], new Intl.Collator(getLocale())).filter(
      (room) => !joined.includes(room)
    );
    for (const room of joined) rows.splice(positions.get(room.id)!, 0, room);
    return rows.slice(0, ROOMS_TO_JOIN_LIMIT);
  });
</script>

<Panel
  title={m('chat.overview.rooms_to_join')}
  count={candidates.length}
  compactActions
  layout="flush"
>
  {#snippet actions()}
    <Button
      bind:element={showAllLink}
      variant="secondary"
      size="compact"
      href={resolve('/chat/[serverId]/rooms', { serverId: serverSegment })}
    >
      {m('chat.overview.show_all_rooms')}
      <span class="iconify icon-[uil--arrow-right] rtl:-scale-x-100" aria-hidden="true"></span>
    </Button>
  {/snippet}
  {#if directory.isLoading}
    <LoadingDots class="h-24" />
  {:else if preview.length}
    <ul class="@container selectable-list" aria-label={m('chat.overview.rooms_to_join')}>
      {#each preview as room, index (room.id)}
        <RoomDirectoryRow
          {room}
          {directory}
          {serverSegment}
          activeCall={activeCallRooms?.has(room.id)}
          focusFallback={() => showAllLink?.focus({ preventScroll: true })}
          onjoin={() => positions.set(room.id, index)}
        />
      {/each}
    </ul>
  {:else}
    <p class="px-4 py-3 text-sm text-muted">
      {m(rooms.length ? 'room.directory.empty_not_joined' : 'room.directory.empty')}
    </p>
  {/if}
</Panel>
