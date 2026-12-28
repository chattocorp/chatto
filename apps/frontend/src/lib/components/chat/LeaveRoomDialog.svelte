<!--
@component

Asks the viewer to confirm that they want to leave a room or conversation. It
says whether they can come back without a new invitation. The caller leaves the
room and decides where the viewer goes next.
-->
<script lang="ts">
  import { m } from '$lib/i18n/messages';
  import { conversationLeavePrompt } from '$lib/render/roomWording';
  import { ConfirmDialog } from '$lib/ui';

  let {
    name,
    isConversation = false,
    usesMemberNames = false,
    canRejoin,
    loading = false,
    onconfirm,
    onclose
  }: {
    /** The label that the viewer sees for the room or conversation. */
    name: string;
    isConversation?: boolean;
    /** The label lists the participants of an unnamed conversation. */
    usesMemberNames?: boolean;
    /** Undefined when the server does not report whether the viewer can rejoin. */
    canRejoin?: boolean;
    loading?: boolean;
    onconfirm: () => void;
    onclose: () => void;
  } = $props();

  const rejoinHint = $derived.by(() => {
    if (isConversation) return m('room.leave.conversation');
    if (canRejoin === undefined) return m('room.leave.rejoin_unknown');
    return canRejoin ? m('room.leave.join_later') : m('room.leave.need_invite');
  });
</script>

<ConfirmDialog
  title={m(isConversation ? 'room.conversation.leave' : 'room.leave.title')}
  actionLabel={m(isConversation ? 'room.conversation.leave' : 'room.leave.action')}
  actionIcon="iconify icon-[uil--sign-out-alt] rtl:-scale-x-100"
  {loading}
  {onconfirm}
  {onclose}
>
  <p>
    {isConversation
      ? conversationLeavePrompt(name, usesMemberNames)
      : m('room.leave.prompt', { room: name })}
  </p>
  <p class="mt-2">{rejoinHint}</p>
</ConfirmDialog>
