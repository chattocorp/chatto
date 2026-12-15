<script lang="ts">
  import { hasFormatIcon } from '$lib/render/roomIcon';
  import { resolve } from '$app/paths';
  import { serverUi } from '$lib/state/server/serverUi';
  import { m } from '$lib/i18n/messages';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { Button } from '$lib/ui/form';
  import { toast } from '$lib/ui/toast';
  import { PageTitle, LoadingDots, AccessDenied } from '$lib/ui';
  import RoomName from '$lib/components/chat/RoomName.svelte';
  import UserAvatar from '$lib/components/UserAvatar.svelte';
  import MessageContent from '$lib/components/MessageContent.svelte';
  import type { RoomsListItem } from '$lib/state/server/navigation';
  import { RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';
  import { joinCallAfterRoomMembership } from '$lib/navigation/joinRoomCall';
  import { captureMutationCompletion } from '$lib/navigation/mutationCompletion';

  let {
    room,
    serverSegment
  }: {
    room: RoomsListItem;
    serverSegment: string;
  } = $props();

  const serverScope = useServerScope();
  const stores = serverScope.store;
  const overviewPath = $derived(resolve('/chat/[serverId]', { serverId: serverSegment }));
  const showsFormatIcon = $derived(hasFormatIcon(room.format));
  const title = $derived(showsFormatIcon ? room.name : `#${room.name}`);
  let joining = $state(false);
  const groupName = $derived(
    serverUi(stores).navigation.roomGroups.find((group) => group.roomIds.includes(room.id))?.name ??
      null
  );
  const description = $derived(room.description?.trim() || null);

  async function joinRoom(): Promise<void> {
    if (joining || !room.viewerCanJoinRoom) return;

    const { id, format } = room;
    const isCurrent = captureMutationCompletion(serverScope);
    const ui = serverUi(stores);
    const shouldAutoJoin = format === RoomFormat.CALL && ui.voiceCall.canAutoJoin;
    joining = true;
    try {
      const result = await ui.roomDirectory.joinRoom(id);
      if (!serverScope.isCurrent()) return;

      if (!result.ok) {
        toast.error(m('room.join.failed'));
        console.error('Error joining room:', result.error);
        return;
      }

      toast.success(
        result.room
          ? m('room.join.success', { room: result.room.name })
          : m('room.join.success_generic')
      );
      if (shouldAutoJoin && isCurrent()) {
        void joinCallAfterRoomMembership({ ...serverScope, isCurrent }, id);
      }
    } finally {
      if (serverScope.isCurrent()) joining = false;
    }
  }
</script>

<PageTitle {title} />

<section
  class="flex min-h-0 min-w-0 flex-1 items-center justify-center overflow-y-auto bg-background px-4 py-8 sm:px-6 sm:py-10"
>
  {#if room.viewerCanJoinRoom}
    <div
      class="flex w-full max-w-lg flex-col items-center panel-shell p-6 text-center panel-shell-raised sm:p-8"
      data-testid="room-join-preview"
    >
      <h1 class="text-2xl font-semibold text-text-top">
        {#if showsFormatIcon}
          <RoomName {...room} />
        {:else}
          {title}
        {/if}
      </h1>

      {#if groupName}
        <p class="mt-1 flex items-center justify-center gap-1.5 text-sm text-muted">
          <span class="iconify icon-[uil--folder]" aria-hidden="true"></span>
          {m('room.join.group_label', { group: groupName })}
        </p>
      {/if}

      {#if description}
        <div class="mt-4 w-full min-w-0 text-start text-text">
          <MessageContent body={description} />
        </div>
      {/if}

      {#await serverUi(stores).roomDirectory.loadJoinPreview(room.id)}
        <LoadingDots class="mt-6 h-20 w-full" label={m('room.join.member_preview_label')} />
      {:then preview}
        {#if preview}
          <div
            class="mt-6 flex min-h-20 w-full flex-col items-center justify-center surface-box rounded-lg px-4 py-4"
            aria-label={m('room.join.member_preview_label')}
          >
            <h2 class="font-medium text-text">
              {m('room.join.member_count', { count: preview.memberCount })}
            </h2>
            {#if preview.sampleMembers.length > 0}
              <div class="mt-3 flex shrink-0 -space-x-2" aria-hidden="true">
                {#each preview.sampleMembers as member (member.id)}
                  <UserAvatar user={member} size="sm" class="ring-2 ring-surface" />
                {/each}
              </div>
            {/if}
          </div>
        {/if}
      {/await}

      <p class="mt-6 text-base leading-7 text-muted">
        {m('room.join.inline_prompt')}
      </p>

      <div class="mt-6 flex flex-wrap justify-center gap-2">
        <Button loading={joining} onclick={() => void joinRoom()}>
          <span aria-hidden="true" class="iconify icon-[uil--plus]"></span>
          {m('room.join.action')}
        </Button>
      </div>
    </div>
  {:else}
    <AccessDenied
      {title}
      message={m('room.join.access_denied')}
      backHref={overviewPath}
      backLabel={m('ui.access_denied.back_to_server')}
    />
  {/if}
</section>
