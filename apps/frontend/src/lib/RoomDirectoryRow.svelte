<!-- @component A room in a directory or Overview list. Only joined and invited rows navigate. -->
<script lang="ts">
  import { tick } from 'svelte';
  import { resolve } from '$app/paths';
  import { RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';
  import { conversationLeavePrompt } from '$lib/render/roomWording';
  import { roomIcon } from '$lib/render/roomIcon';
  import { toast } from '$lib/ui/toast';
  import { m } from '$lib/i18n/messages';
  import { formatNumber } from '$lib/utils/formatNumber';
  import { isNewRoom } from '$lib/serverOverview';
  import { ConfirmDialog, HelpTooltip, Pill, PulseIcon, UnreadDot } from '$lib/ui';
  import { Button } from '$lib/ui/form';
  import type { RoomDirectoryStore, DirectoryRoom } from '$lib/state/server/roomDirectory';

  let {
    room,
    directory,
    serverSegment,
    activeCall = false,
    focusFallback,
    onjoin
  }: {
    room: DirectoryRoom;
    directory: RoomDirectoryStore;
    serverSegment: string;
    activeCall?: boolean;
    /** Return focus to the list owner if leaving removes the row or its action. */
    focusFallback: () => void;
    /** Reserve this row's position before membership updates arrive. */
    onjoin?: () => void;
  } = $props();

  let statusControl = $state<HTMLButtonElement | HTMLAnchorElement>();
  let roomLink = $state<HTMLAnchorElement>();
  let leaveConfirmVisible = $state(false);
  const icon = $derived(roomIcon(room));
  const iconLabel = $derived(icon.labelKey ? m(icon.labelKey) : undefined);
  const joined = $derived(directory.isJoined(room.id));
  const invited = $derived(!!room.viewerInvitation);
  const joining = $derived(directory.joiningIds.has(room.id));
  const leaving = $derived(directory.leavingIds.has(room.id));
  const linked = $derived(joined || invited);
  const members = $derived(
    room.isUniversal
      ? m('room.directory.everyone')
      : room.memberCount != null
        ? m('room.join.member_count', { count: room.memberCount })
        : undefined
  );

  async function handleJoin() {
    const restoreFocus = document.activeElement === statusControl;
    onjoin?.();
    const result = await directory.joinRoom(room.id);
    if (result.ok) {
      toast.success(
        result.room
          ? m('room.join.success', { room: result.room.name })
          : m('room.join.success_generic')
      );
    } else {
      toast.error(m('room.join.failed'));
      console.error('Error joining room:', result.error);
    }

    // The disabled Join button loses focus. Do not disturb a viewer who moved on.
    await tick();
    if (restoreFocus && document.activeElement === document.body) {
      (roomLink ?? statusControl)?.focus({ preventScroll: true });
    }
  }

  async function confirmLeaveRoom() {
    const { id: roomId, name, isConversation, usesMemberNames } = room;
    leaveConfirmVisible = false;
    const result = await directory.leaveRoom(roomId);
    if (result.ok) {
      toast.success(
        isConversation
          ? usesMemberNames
            ? m('room.conversation.left_members', { members: name })
            : m('room.conversation.left', { room: name })
          : result.room
            ? m('room.directory.left', { room: result.room.name })
            : m('room.directory.left_generic')
      );
    } else {
      toast.error(m(isConversation ? 'room.conversation.leave_failed' : 'room.leave.failed'));
      console.error('Error leaving room:', result.error);
    }

    // The dialog's trigger was disabled during Leave and may have been replaced.
    await tick();
    if (document.activeElement !== document.body) return;
    if (statusControl?.isConnected) statusControl.focus({ preventScroll: true });
    else focusFallback();
  }
</script>

<li
  class={[
    'relative grid min-w-0 grid-cols-[1.25rem_minmax(0,1fr)_auto] items-center gap-x-3 px-2 py-2 @min-[40rem]:h-10 @min-[40rem]:grid-cols-[1.25rem_minmax(0,14rem)_minmax(0,1fr)_4rem_6.5rem] @min-[40rem]:py-1',
    linked ? 'selectable-list-item' : 'rounded-md'
  ]}
>
  <span class="flex size-5 items-center justify-center text-muted/70">
    {#if joined && activeCall && room.format === RoomFormat.CALL}
      <span class="flex text-action" role="img" aria-label={m('room_list.active_call')}>
        <PulseIcon icon="icon-[uil--phone]" />
      </span>
    {:else}
      <span
        role={iconLabel ? 'img' : undefined}
        aria-label={iconLabel}
        aria-hidden={iconLabel ? undefined : true}
        title={room.isUniversal ? m('room.directory.universal_title') : iconLabel}
        class={['text-center', icon.className]}>{icon.text}</span
      >
    {/if}
  </span>
  <div class="flex min-w-0 flex-1 items-center gap-1.5">
    {#if linked}
      <a
        bind:this={roomLink}
        title={room.name}
        href={resolve('/chat/[serverId]/[roomId]', { serverId: serverSegment, roomId: room.id })}
        class="min-w-0 truncate font-semibold text-text-top after:absolute after:inset-0 after:rounded-md focus-visible:outline-none focus-visible:after:outline-2 focus-visible:after:outline-action"
        ><bdi>{room.name}</bdi></a
      >
    {:else}
      <span title={room.name} class="min-w-0 truncate font-semibold text-text-top"
        ><bdi>{room.name}</bdi></span
      >
    {/if}
    {#if !joined && isNewRoom(room.createdAt)}
      <!-- Only rooms to discover: a joined room is already known. The dot names itself New. -->
      <span
        class="flex shrink-0"
        role="img"
        aria-label={m('room.directory.new')}
        title={m('room.directory.new')}
      >
        <UnreadDot color="action" />
      </span>
    {/if}
  </div>

  {#if members || room.description}
    <div
      class="col-start-2 row-start-2 flex min-w-0 items-baseline gap-x-1.5 text-sm text-muted @min-[40rem]:contents"
    >
      {#if members}
        <span
          class="shrink-0 whitespace-nowrap tabular-nums @min-[40rem]:col-start-4 @min-[40rem]:row-start-1 @min-[40rem]:justify-self-end"
          title={room.isUniversal ? m('room.directory.universal_title') : members}
        >
          {#if room.isUniversal}
            {members}
          {:else if room.memberCount != null}
            <span class="@min-[40rem]:sr-only">{members}</span>
            <span class="hidden items-center gap-1 @min-[40rem]:inline-flex" aria-hidden="true">
              <span aria-hidden="true" class="iconify icon-[uil--users-alt]"></span>{formatNumber(
                room.memberCount
              )}
            </span>
          {/if}
        </span>
        {#if room.description}<span aria-hidden="true" class="@min-[40rem]:hidden">·</span>{/if}
      {/if}
      {#if room.description}
        <span
          class="min-w-0 flex-1 truncate @min-[40rem]:col-start-3 @min-[40rem]:row-start-1"
          title={room.description}><bdi>{room.description}</bdi></span
        >
      {/if}
    </div>
  {/if}
  <div
    class="col-start-3 row-span-2 row-start-1 flex items-center justify-end gap-1 whitespace-nowrap @min-[40rem]:col-start-5 @min-[40rem]:row-span-1"
  >
    {#if joined && room.isUniversal}
      <span
        class="inline-flex h-8 items-center gap-1 border border-transparent px-3 text-xs font-medium text-muted"
        ><span aria-hidden="true" class="iconify icon-[uil--check]"></span>{m(
          'room.directory.joined'
        )}</span
      >
    {:else if joined}
      <div class="group/leave relative z-10">
        <Button
          bind:element={statusControl}
          variant="danger-ghost"
          size="xs"
          loading={leaving}
          disabled={leaving}
          label={room.isConversation
            ? m('room.conversation.leave')
            : m('room.directory.joined_leave', { room: room.name })}
          onclick={() => (leaveConfirmVisible = true)}
        >
          {#if leaving}
            {m('room.directory.leaving')}
          {:else}
            <!-- Both states share one grid cell, so the swap does not change the width. -->
            <span class="grid justify-items-end">
              <span
                class="col-start-1 row-start-1 inline-flex items-center gap-1 group-focus-within/leave:invisible group-hover/leave:invisible"
              >
                <span aria-hidden="true" class="iconify icon-[uil--check]"></span>
                <span>{m('room.directory.joined')}</span>
              </span>
              <span
                class="invisible col-start-1 row-start-1 inline-flex items-center gap-1 group-focus-within/leave:visible group-hover/leave:visible"
              >
                <span aria-hidden="true" class="iconify icon-[uil--sign-out-alt] rtl:-scale-x-100"
                ></span>
                <span>{m('room.directory.leave')}</span>
              </span>
            </span>
          {/if}
        </Button>
      </div>
    {:else if invited}
      <Pill tone="action" class="inline-flex items-center gap-1">
        <span aria-hidden="true" class="iconify icon-[uil--envelope-alt]"></span>
        {m('room.directory.invited')}
      </Pill>
    {:else if room.viewerCanJoinRoom || joining}
      <Button
        bind:element={statusControl}
        variant="secondary"
        size="xs"
        loading={joining}
        disabled={joining}
        label={m('room.directory.join_room', { room: room.name })}
        onclick={handleJoin}
      >
        {#if joining}
          {m('room.directory.joining')}
        {:else}
          <span aria-hidden="true" class="iconify icon-[uil--plus]"></span>
          {m('room.directory.join')}
        {/if}
      </Button>
    {:else}
      <Pill tone="muted" class="inline-flex items-center gap-1">
        <span aria-hidden="true" class="iconify icon-[uil--lock]"></span>
        {m('room.directory.restricted')}
      </Pill>
      <HelpTooltip>{m('room.directory.restricted_title')}</HelpTooltip>
    {/if}
  </div>
  {#if leaveConfirmVisible}
    <ConfirmDialog
      bind:visible={leaveConfirmVisible}
      title={m(room.isConversation ? 'room.conversation.leave' : 'room.leave.title')}
      actionLabel={m(room.isConversation ? 'room.conversation.leave' : 'room.leave.action')}
      actionIcon="iconify icon-[uil--sign-out-alt] rtl:-scale-x-100"
      onconfirm={confirmLeaveRoom}
      onclose={() => (leaveConfirmVisible = false)}
    >
      {room.isConversation
        ? conversationLeavePrompt(room.name, room.usesMemberNames)
        : m('room.directory.leave_confirm', { room: room.name })}
    </ConfirmDialog>
  {/if}
</li>
