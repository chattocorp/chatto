<!-- @component Active call status and actions that keep the conversation visible. -->
<script lang="ts">
  import PaneSection from '$lib/components/chat/PaneSection.svelte';
  import CallParticipantAvatars from '$lib/components/voice/CallParticipantAvatars.svelte';
  import { m } from '$lib/i18n/messages';
  import { getReactiveLocale } from '$lib/i18n/state.svelte';
  import { idleState } from '$lib/state/idle.svelte';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { serverUi } from '$lib/state/server/serverUi';
  import { getVoiceCallJoinErrorMessage } from '$lib/state/server/voiceCall.svelte';
  import { ConfirmDialog, PulseIcon } from '$lib/ui';
  import { Button } from '$lib/ui/form';
  import { toast } from '$lib/ui/toast';

  let { roomId, livekitUrl, onOpen }: { roomId: string; livekitUrl: string; onOpen: () => void } =
    $props();

  const scope = useServerScope();
  const ui = serverUi(scope.store);
  const call = ui.voiceCall;
  const joined = $derived(call.isInCall(roomId));
  const canJoin = $derived(call.permissionsFor(roomId).join);
  const participants = $derived(ui.activeCallRooms.getParticipants(roomId));
  const names = $derived(
    new Intl.ListFormat(getReactiveLocale(), { style: 'short' }).format(
      participants.map((participant) => participant.displayName || participant.login)
    )
  );
  const switching = $derived(!joined && idleState.isInAnyCall);
  let joining = $state(false);
  let confirmSwitch = $state(false);
  const busy = $derived(joining || call.connecting);

  async function join() {
    confirmSwitch = false;
    if (busy || joined || !canJoin || !ui.activeCallRooms.has(roomId)) return;
    const targetRoomId = roomId;
    joining = true;
    try {
      await call.join(livekitUrl, targetRoomId);
    } catch (error) {
      if (!scope.isCurrent()) return;
      scope.store.handleVoiceCallJoinFailed(targetRoomId);
      toast.error(getVoiceCallJoinErrorMessage(error));
    } finally {
      joining = false;
    }
  }

  function requestJoin() {
    if (switching) confirmSwitch = true;
    else void join();
  }
</script>

<div
  class="shrink-0 border-b border-border"
  data-testid="room-call-header"
  role="region"
  aria-label={joined ? m('voice.in_this_call') : m('room_list.active_call')}
>
  <PaneSection backgroundClass="bg-action/8" items={[]}>
    {#snippet content()}
      <div class="flex min-w-0 items-center gap-2 ps-2 text-sm text-muted">
        <PulseIcon icon="icon-[uil--phone]" class="shrink-0 text-action" />
        {#if participants.length}
          <CallParticipantAvatars {participants} layout="roomHeader" />
          <span class="min-w-0 truncate" title={names}>{names}</span>
        {:else if !canJoin && !joined}
          <span>{m('room_list.active_call')}</span>
        {/if}
        {#if canJoin || joined}
          <div class="ms-auto shrink-0">
            {#if !joined}
              <Button
                size="sm"
                loading={busy}
                loadingText={m('voice.joining')}
                onclick={requestJoin}
              >
                {switching ? m('voice.switch_call') : m('voice.join_call')}
              </Button>
            {:else}
              <Button size="sm" variant="secondary" onclick={onOpen}>{m('voice.open_call')}</Button>
            {/if}
          </div>
        {/if}
      </div>
    {/snippet}
  </PaneSection>
</div>

{#if confirmSwitch && canJoin && !joined}
  <ConfirmDialog
    title={m('voice.switch_call')}
    actionLabel={m('voice.switch_call')}
    tone="warning"
    onconfirm={join}
    onclose={() => (confirmSwitch = false)}
  >
    {m('voice.switch_call_confirm')}
  </ConfirmDialog>
{/if}
