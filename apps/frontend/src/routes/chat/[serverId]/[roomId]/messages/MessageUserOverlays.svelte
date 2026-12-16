<!--
@component

Hosts the message author's profile menu and member actions outside the virtual list.
-->
<script lang="ts">
  import { startDMWith } from '$lib/dm/startDM';
  import RoomMemberRemoval, {
    type MemberRemoval,
    type ModerationLoader
  } from '$lib/components/moderation/RoomMemberRemoval.svelte';
  import { ContextMenu, LoadingDots, LoadRetry } from '$lib/ui';
  import { m } from '$lib/i18n/messages';
  import type { MessageUserInteractionState } from './messageUserInteractions.svelte';

  type UserContextMenuModule = typeof import('$lib/components/menus/UserContextMenu.svelte');

  let userContextMenuModule: Promise<UserContextMenuModule> | null = null;
  let userContextMenuLoadAttempt = $state(0);

  function importUserContextMenu(): Promise<UserContextMenuModule> {
    return import('$lib/components/menus/UserContextMenu.svelte');
  }

  function loadUserContextMenu(_attempt: number) {
    userContextMenuModule ??= userContextMenuLoader().catch((error: unknown) => {
      userContextMenuModule = null;
      throw error;
    });
    return userContextMenuModule;
  }

  let {
    interactions,
    serverId,
    roomId,
    currentUserId,
    canStartDMs,
    canBanRoomMembers,
    isUniversal = false,
    isConversation = false,
    isConversationMember = false,
    onOpenProfile,
    userContextMenuLoader = importUserContextMenu,
    banRoomMemberModalLoader
  }: {
    interactions: MessageUserInteractionState;
    serverId: string;
    roomId: string;
    currentUserId?: string;
    canStartDMs: boolean;
    canBanRoomMembers: boolean;
    isUniversal?: boolean;
    isConversation?: boolean;
    isConversationMember?: boolean;
    onOpenProfile?: (userId: string) => void;
    userContextMenuLoader?: () => Promise<UserContextMenuModule>;
    banRoomMemberModalLoader?: ModerationLoader;
  } = $props();

  let removal = $state.raw<MemberRemoval | null>(null);
  const isOtherMember = $derived(
    !!interactions.user &&
      !interactions.user.deleted &&
      !!currentUserId &&
      interactions.user.id !== currentUserId &&
      interactions.hasCurrentMember(interactions.user.id)
  );

  function openRemovalDialog(action: MemberRemoval['action']) {
    if (!interactions.user || !isOtherMember) return;
    removal = { roomId, member: interactions.user, action };
    interactions.close();
  }
</script>

{#snippet loadError(onretry: () => void)}
  <LoadRetry {onretry} />
{/snippet}

{#if interactions.user && interactions.anchorRect}
  {#await loadUserContextMenu(userContextMenuLoadAttempt)}
    <ContextMenu
      anchor={interactions.anchorRect}
      ariaLabel={m('common.loading')}
      onclose={() => interactions.close()}
    >
      <LoadingDots class="m-2 h-28 w-64 max-w-full" />
    </ContextMenu>
  {:then { default: UserContextMenu }}
    <UserContextMenu
      user={interactions.user}
      anchorRect={interactions.anchorRect}
      canSendMessage={canStartDMs && !interactions.user.deleted}
      {isConversation}
      canBanFromRoom={isOtherMember && canBanRoomMembers}
      onRemoveFromConversation={isOtherMember && isConversationMember
        ? () => openRemovalDialog('remove')
        : undefined}
      onSendMessage={() => startDMWith(serverId, interactions.user!.id)}
      onBanFromRoom={() => openRemovalDialog('moderate')}
      {onOpenProfile}
      onClose={() => interactions.close()}
    />
  {:catch}
    <ContextMenu
      anchor={interactions.anchorRect}
      role="alertdialog"
      ariaLabel={m('common.error.generic')}
      onclose={() => interactions.close()}
    >
      {@render loadError(() => (userContextMenuLoadAttempt += 1))}
    </ContextMenu>
  {/await}
{/if}

{#if removal && removal.roomId === roomId}
  <RoomMemberRemoval
    {removal}
    {isConversation}
    {isConversationMember}
    {canBanRoomMembers}
    {isUniversal}
    moderationLoader={banRoomMemberModalLoader}
    onclose={() => (removal = null)}
  />
{/if}
