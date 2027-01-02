<!--
@component

Confirms the action chosen in the member list or a message author's menu.
A change in permissions may hide the dialog, but must never switch the RPC.
-->
<script module lang="ts">
  import type { RoomMember } from '$lib/state/room';

  /** Keep the chosen command tied to its original room and member. */
  export type MemberRemoval = {
    roomId: string;
    member: RoomMember;
    action: 'remove' | 'moderate';
  };

  export type ModerationLoader = () => Promise<typeof import('./RemoveRoomUserModal.svelte')>;
  const loadModeration: ModerationLoader = () => import('./RemoveRoomUserModal.svelte');
</script>

<script lang="ts">
  import { createRoomCommandAPI, type RoomSuspensionChoice } from '@chatto/client/api/rooms';
  import { accountNameToken } from '@chatto/client/timeline/accountName';
  import AccountNameTokens from '$lib/components/users/AccountNameTokens.svelte';
  import { m } from '$lib/i18n/messages';
  import { useServerScope } from '$lib/state/servers/scope.svelte';
  import { ConfirmDialog, Dialog, LoadingDots, LoadRetry } from '$lib/ui';
  import { toast } from '$lib/ui/toast';
  import { errorMessage, toastError } from '$lib/utils/errorMessage';

  let {
    removal,
    isConversation,
    isConversationMember,
    canBanRoomMembers,
    isUniversal,
    moderationLoader = loadModeration,
    onclose
  }: {
    removal: MemberRemoval;
    isConversation: boolean;
    isConversationMember: boolean;
    canBanRoomMembers: boolean;
    isUniversal: boolean;
    moderationLoader?: ModerationLoader;
    onclose: () => void;
  } = $props();

  const serverScope = useServerScope();
  let submitting = $state(false);
  let error = $state<string | null>(null);
  let attempt = $state(0);
  const member = $derived(removal.member);
  const name = $derived(member.displayName || member.login);

  function load(_attempt: number) {
    return moderationLoader();
  }

  async function submit(moderation?: { reason: string; suspension: RoomSuspensionChoice }) {
    if (submitting) return;
    submitting = true;
    error = null;
    const target = { roomId: removal.roomId, userId: member.id };
    try {
      const api = serverScope.connection.getAPI(createRoomCommandAPI);
      if (moderation) {
        await api.removeUser({ ...target, ...moderation });
      } else {
        await api.removeMember(target);
      }
    } catch (cause) {
      if (!serverScope.isCurrent()) return;
      const fallback = m(
        isConversation ? 'room.conversation.remove_failed' : 'room.sidebar.remove_failed'
      );
      if (moderation) error = errorMessage(cause, fallback);
      else toastError(cause, fallback);
      return;
    } finally {
      submitting = false;
    }
    if (!serverScope.isCurrent()) return;
    toast.success({
      text: m(isConversation ? 'room.conversation.removed' : 'room.sidebar.remove_success', {
        name: accountNameToken(0)
      }),
      accounts: [{ name, identity: { isBot: member.isBot, deleted: member.deleted } }]
    });
    onclose();
  }
</script>

{#if removal.action === 'remove' && isConversationMember}
  <ConfirmDialog
    title={m('room.moderation.remove_from_conversation')}
    actionLabel={m('room.moderation.remove_from_conversation')}
    actionIcon="iconify icon-[uil--user-minus]"
    loading={submitting}
    onconfirm={() => void submit()}
    {onclose}
  >
    <AccountNameTokens
      text={m('room.sidebar.remove_from_conversation', { name: accountNameToken(0) })}
      accounts={[{ name, identity: member }]}
    />
  </ConfirmDialog>
{:else if removal.action === 'moderate' && canBanRoomMembers}
  {#await load(attempt)}
    <Dialog
      visible
      title={isConversation ? m('room.moderation.moderate') : m('room.moderation.remove_action')}
      {onclose}
    >
      <LoadingDots class="h-24 w-full" />
    </Dialog>
  {:then { default: RemoveRoomUserModal }}
    <RemoveRoomUserModal
      user={member}
      {isConversation}
      {isUniversal}
      {submitting}
      {error}
      onconfirm={(reason, suspension) => void submit({ reason, suspension })}
      {onclose}
    />
  {:catch}
    <Dialog visible title={m('common.error.generic')} {onclose}>
      <LoadRetry onretry={() => (attempt += 1)} />
    </Dialog>
  {/await}
{/if}
