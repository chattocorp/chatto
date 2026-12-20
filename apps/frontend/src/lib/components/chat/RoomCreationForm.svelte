<!-- @component Run the room creation steps once and resume failed membership changes in the same room. -->
<script module lang="ts">
  export { isolatedTitle };
</script>

<script lang="ts">
  import { onDestroy, tick, type Snippet } from 'svelte';
  import { StaleResponseError } from '@chatto/client/api/connect';
  import { Code, ConnectError } from '@connectrpc/connect';
  import { createRoomCommandAPI, type RoomCommandAPI } from '@chatto/client/api/rooms';
  import { RoomThreadingMode } from '@chatto/client/util/roomThreading';
  import { sendRoomInvitations, submitRoomMembers, type SelectedPerson } from './submitRoomMembers';
  import RoomInvitees from './RoomInvitees.svelte';
  import { shouldAutoFocus } from '$lib/utils/shouldAutoFocus';
  import type { RoomMemberCandidate } from '$lib/query/roomMembers';
  import { toast } from '$lib/ui/toast';
  import { m } from '$lib/i18n/messages';
  import { registerServerQueryCacheRemovalListener } from '$lib/query/cacheRegistry';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { createSessionGuard } from '$lib/state/server/sessionGuard.svelte';
  import { FormDialog } from '$lib/ui';
  import { Button, Checkbox } from '$lib/ui/form';
  import { errorMessage } from '$lib/utils/errorMessage';

  let {
    title,
    titleContent,
    submitLabel,
    submitIcon,
    room,
    people = [],
    valid,
    visible = $bindable(true),
    onnameconflict,
    onclose,
    onready,
    onopenroom,
    onopensettings,
    children
  }: {
    title: string;
    titleContent?: Snippet;
    submitLabel: string;
    submitIcon: string;
    room: Parameters<RoomCommandAPI['createRoom']>[0];
    people?: readonly SelectedPerson[];
    valid: boolean;
    visible?: boolean;
    onnameconflict?: () => void;
    onclose?: () => void;
    onready?: () => void;
    onopensettings?: (roomId: string) => void;
    onopenroom?: (roomId: string) => void;
    children: Snippet<[loading: boolean, clearError: () => void]>;
  } = $props();

  const scope = useServerScope();
  const session = createSessionGuard(scope, 'privacy-reset');
  let loading = $state(false);
  let error = $state<string | null>(null);
  const conversation = $derived(!room.groupId);
  // A retry resumes at the first incomplete step. Never create a second room.
  let created = $state<{
    id: string;
    join: boolean;
    pending: { recipient: SelectedPerson; retry: boolean; message?: string }[];
  } | null>(null);
  let ready = $state(false);
  let selected = $state<RoomMemberCandidate[]>([]);
  const readyTitle = $derived(
    room.name
      ? m('room.create.ready_title', { room: room.name })
      : m('room.create.ready_title_unnamed')
  );
  const hasFailedAdds = $derived(created?.pending.some((item) => item.message) ?? false);
  const canSubmit = $derived(
    created ? !hasFailedAdds || created.pending.some((item) => item.retry) : valid
  );

  // A reset can discard a successful create response. Dismiss this submission
  // instead of offering a second create or keeping private recipients on screen.
  onDestroy(
    registerServerQueryCacheRemovalListener((serverId, reason) => {
      // Creator grants can refresh permissions before CreateRoom returns.
      // Discard any private recipient selection without losing a grouped creation.
      if (serverId !== scope.serverId) return;
      if (reason === 'refresh' && !conversation) {
        if (ready) {
          session.invalidate();
          selected = [];
          clearError();
        }
        return;
      }
      if (reason !== 'refresh' || loading || created || ready) close();
    })
  );

  onDestroy(
    scope.store.onRoomAccessLost(({ roomId, messagesOnly }) => {
      if (created?.id === roomId && !messagesOnly && ready) close();
    })
  );

  function dismiss() {
    if (ready && created && scope.isCurrent()) onopenroom?.(created.id);
    else close();
  }

  function clearError() {
    error = null;
  }

  function close() {
    session.invalidate();
    ready = false;
    selected = [];
    visible = false;
    onclose?.();
  }

  async function submit() {
    if (loading || !canSubmit) return;
    const snapshot = session.snapshot();
    const current = () => session.isCurrent(snapshot);

    loading = true;
    error = null;
    try {
      if (ready && created) {
        const roomId = created.id;
        if (selected.length) {
          const result = await sendRoomInvitations(scope, roomId, selected, current);
          if (!current()) return;
          if (result.error) {
            selected = result.selected;
            error = result.error;
            return;
          }
          toast.success(m('room.invitation.sent'));
        }
        onopenroom?.(roomId);
        return;
      }
      const api = scope.connection.getAPI(createRoomCommandAPI);
      if (!created) {
        const pending = people.map((recipient) => ({ recipient, retry: true }));
        const join = !room.private;
        const result = await api.createRoom({
          description: null,
          universal: false,
          threadingMode: RoomThreadingMode.ENABLED,
          ...room
        });
        if (!current()) return;
        if (!result?.id) {
          error = m(conversation ? 'room.conversation.create_failed' : 'room.create.failed');
          return;
        }
        created = { id: result.id, join, pending };
      }
      const saved = created;
      if (saved.join) {
        await api.joinRoom(saved.id);
        if (!current()) return;
        saved.join = false;
      }
      // A create response may arrive before the room is visible to the router.
      try {
        await scope.store.ensureRoomAvailable(saved.id);
      } catch (cause) {
        if (cause instanceof StaleResponseError) throw cause;
        if (current())
          error = m(conversation ? 'room.conversation.open_failed' : 'room.create.open_failed');
        return;
      }
      if (!current()) return;
      if (saved.pending.length) {
        const recipients = saved.pending.filter((item) => item.retry).map((item) => item.recipient);
        const failed = await submitRoomMembers(
          recipients,
          current,
          'room.create.person_failed',
          (userId) => api.addMember({ roomId: saved.id, userId, includeHistory: false })
        );
        if (!current()) return;
        if (failed.length) {
          saved.pending = failed.map((item) => ({ ...item, retry: true }));
          return;
        }
      }
      if (conversation) {
        onopenroom?.(saved.id);
      } else {
        ready = true;
        onready?.();
        loading = false;
        await tick();
        if (current() && shouldAutoFocus()) document.getElementById('new-room-invitees')?.focus();
      }
    } catch (cause) {
      if (!current()) return;
      if (cause instanceof StaleResponseError) {
        close();
        return;
      }
      if (
        !created &&
        !room.private &&
        onnameconflict &&
        cause instanceof ConnectError &&
        cause.code === Code.AlreadyExists
      ) {
        onnameconflict();
        return;
      }
      const fallback = created
        ? m('common.action_unavailable')
        : m(conversation ? 'room.conversation.create_failed' : 'room.create.failed');
      error = cause instanceof ConnectError ? errorMessage(cause, fallback) : fallback;
    } finally {
      loading = false;
    }
  }
</script>

{#snippet isolatedTitle(template: string, value: string)}
  {@const [before, after] = template.split('{name}')}
  {before}<bdi>{value}</bdi>{after}
{/snippet}

{#snippet readyHeading()}
  {#if room.name}
    {@render isolatedTitle(m('room.create.ready_title', { room: '{name}' }), room.name)}
  {:else}
    {readyTitle}
  {/if}
{/snippet}

<FormDialog
  bind:visible
  size="md"
  title={ready ? readyTitle : title}
  titleContent={ready ? readyHeading : titleContent}
  hideCancel={ready}
  submitLabel={ready
    ? selected.length
      ? m('room.create.invite_and_open')
      : m('room.create.open_room')
    : created
      ? m(conversation ? 'common.retry' : 'room.create.retry')
      : submitLabel}
  submitIcon={ready
    ? selected.length
      ? 'iconify icon-[uil--user-plus]'
      : 'iconify icon-[uil--arrow-right] rtl:-scale-x-100'
    : created
      ? 'iconify icon-[uil--redo] rtl:-scale-x-100'
      : submitIcon}
  submitLoadingText={created ? m('common.loading') : m('room.create.creating')}
  {loading}
  disabled={!canSubmit}
  {error}
  onsubmit={submit}
  oncloserequest={() => session.invalidate()}
  onclose={dismiss}
>
  {#snippet secondaryActions()}
    {#if ready && created && onopensettings}
      {@const id = created.id}
      <Button
        type="button"
        variant="secondary"
        disabled={loading}
        onclick={() => onopensettings?.(id)}>{m('room_list.open_room_settings')}</Button
      >
    {:else if created && hasFailedAdds && !loading && !error}
      {@const result = created}
      <Button type="button" variant="secondary" onclick={() => onopenroom?.(result.id)}
        >{m('chat.user_menu.send_message')}</Button
      >
    {/if}
  {/snippet}
  {#if ready && created}
    <p role="status">
      {room.private ? m('room.create.ready_private') : m('room.create.ready_public')}
      {#if !scope.store.permissions.canManageServer}
        {m('room.create.ready_permissions')}
      {/if}
    </p>
    <RoomInvitees
      roomId={created.id}
      id="new-room-invitees"
      label={m('room.create.invite_label')}
      bind:selected
      disabled={loading}
    />
  {:else if created && (error || hasFailedAdds)}
    <p role="status">
      {conversation ? m('room.create.conversation_started') : m('room.management.room_created')}
    </p>
    {#if hasFailedAdds}
      <fieldset class="flex min-w-0 flex-col gap-2" disabled={loading}>
        <legend class="mb-2 font-medium">{m('room.create.add_people')}</legend>
        {#each created.pending as item (item.recipient.id)}
          <Checkbox
            id={`retry-add-${item.recipient.id}`}
            bind:checked={item.retry}
            label={item.message}
          />
        {/each}
      </fieldset>
    {/if}
  {:else}
    {@render children(loading, clearError)}
  {/if}
</FormDialog>
