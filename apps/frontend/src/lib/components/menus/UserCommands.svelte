<!--
@component

The commands for a user: Open conversation, View profile, Edit profile, Manage
bot, View in admin, Copy user ID, and removal actions.
A command shows only when the host supplies what it needs and the viewer may
use it. Render it inside a menu context: a `ContextMenu`, or a host that calls
`provideMenuContext`, such as the room sidebar's Profile View.
-->
<script lang="ts">
  import { resolve } from '$app/paths';
  import { m } from '$lib/i18n/messages';
  import { serverIdToSegment } from '$lib/navigation';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { getLiveBotOwnerUserId } from '$lib/state/userProfiles.svelte';
  import { MenuItem } from '$lib/ui';
  import { toast } from '$lib/ui/toast';

  let {
    user,
    canSendMessage = false,
    canBanFromRoom = false,
    isConversation = false,
    onSendMessage,
    onRemoveFromConversation,
    onBanFromRoom,
    onOpenProfile,
    onClose
  }: {
    user: {
      id: string;
      isBot?: boolean;
      /** Public human owner of an active bot. */
      bot?: { ownerUserId: string };
      deleted?: boolean;
    };
    canSendMessage?: boolean;
    canBanFromRoom?: boolean;
    isConversation?: boolean;
    onSendMessage?: () => void;
    /** A participant removal can identify the actor in the conversation. */
    onRemoveFromConversation?: () => void;
    onBanFromRoom?: () => void;
    /** Shows "View profile" when set. */
    onOpenProfile?: (userId: string) => void;
    /** Called after a command that leaves the surface, for example to close a menu. */
    onClose?: () => void;
  } = $props();

  const serverScope = useServerScope();
  const botOwnerUserId = $derived(
    user.isBot ? getLiveBotOwnerUserId(user.id, user.bot?.ownerUserId ?? null) : null
  );
  // The bot's owner, bot managers, and account managers can open its management
  // page; the page itself enforces the same rule through BotService.GetBot.
  const manageBotHref = $derived.by(() => {
    if (!user.isBot || user.deleted) return null;
    const permissions = serverScope.store.permissions;
    const isOwner = !!botOwnerUserId && botOwnerUserId === serverScope.store.accountId;
    const canManage =
      permissions.loaded && (permissions.canManageBots || permissions.canAdminManageAccounts);
    if (!isOwner && !canManage) return null;
    return resolve('/chat/[serverId]/manage/server/bots/[botId]', {
      serverId: serverIdToSegment(serverScope.serverId),
      botId: user.id
    });
  });
  const adminUserHref = $derived(
    serverScope.store.permissions.loaded && serverScope.store.permissions.canAdminViewUsers
      ? resolve('/chat/[serverId]/manage/server/members/[userId]', {
          serverId: serverIdToSegment(serverScope.serverId),
          userId: user.id
        })
      : null
  );
  const editProfileHref = $derived(
    !user.isBot && !user.deleted && user.id === serverScope.store.accountId
      ? resolve('/chat/[serverId]/settings/profile', {
          serverId: serverIdToSegment(serverScope.serverId)
        })
      : null
  );
  function handleSendMessage() {
    onSendMessage?.();
    onClose?.();
  }

  function handleBanFromRoom() {
    onBanFromRoom?.();
  }

  function handleOpenProfile() {
    onOpenProfile?.(user.id);
    onClose?.();
  }

  async function handleCopyUserId(): Promise<void> {
    try {
      const write = navigator.clipboard.writeText(user.id);
      onClose?.();
      await write;
      toast.success(m('common.copied_to_clipboard'));
    } catch {
      toast.error(m('common.error.generic'));
    }
  }
</script>

{#if canSendMessage && !user.deleted}
  <MenuItem icon="icon-[uil--comment-alt-message]" onclick={handleSendMessage}>
    {m('chat.user_menu.send_message')}
  </MenuItem>
{/if}
{#if onOpenProfile}
  <MenuItem icon="icon-[uil--user]" onclick={handleOpenProfile}>
    {m('chat.user_menu.view_profile')}
  </MenuItem>
{/if}
{#if editProfileHref}
  <MenuItem
    href={editProfileHref}
    icon="icon-[uil--edit]"
    onclick={() => onClose?.()}
    dataTestid="edit-own-profile"
  >
    {m('chat.user_menu.edit_profile')}
  </MenuItem>
{/if}
{#if manageBotHref}
  <MenuItem
    href={manageBotHref}
    icon="icon-[uil--robot]"
    onclick={() => onClose?.()}
    dataTestid="manage-bot"
  >
    {m('chat.user_menu.manage_bot')}
  </MenuItem>
{/if}
{#if adminUserHref}
  <MenuItem
    href={adminUserHref}
    icon="icon-[uil--servers]"
    onclick={() => onClose?.()}
    dataTestid="view-user-admin"
  >
    {m('chat.user_menu.view_in_admin')}
  </MenuItem>
{/if}
<MenuItem icon="icon-[uil--copy]" onclick={() => void handleCopyUserId()} dataTestid="copy-user-id">
  {m('chat.user_menu.copy_user_id')}
</MenuItem>
{#if onRemoveFromConversation}
  <MenuItem icon="icon-[uil--user-minus]" tone="danger" onclick={onRemoveFromConversation}>
    {m('room.moderation.remove_from_conversation')}
  </MenuItem>
{/if}
{#if canBanFromRoom}
  <MenuItem
    icon={isConversation ? 'icon-[uil--shield]' : 'icon-[uil--user-minus]'}
    tone="danger"
    onclick={handleBanFromRoom}
  >
    {#if isConversation}
      {m('room.moderation.moderate')}
    {:else}
      {m('room.moderation.remove_action')}
    {/if}
  </MenuItem>
{/if}
