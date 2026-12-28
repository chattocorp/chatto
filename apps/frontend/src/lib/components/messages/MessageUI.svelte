<!-- The parent keys this instance by room and original message, including for echoes. -->
<script lang="ts">
  import { onMount, tick } from 'svelte';
  import { isNetworkError } from '@chatto/client/api/connect';
  import { Code, ConnectError } from '@connectrpc/connect';
  import type {
    LiveMessageUIHandle,
    MessageUIState,
    Server,
    MessageUITarget
  } from '@chatto/client';
  import { m } from '$lib/i18n/messages';
  import { errorMessage, loadErrorMessage } from '$lib/utils/errorMessage';
  import { Button } from '$lib/ui/form';
  import Deadline from '$lib/lifecycle/Deadline.svelte';
  import GenUIRenderer from './genui/GenUIRenderer.svelte';

  let {
    server,
    roomId,
    messageId,
    archived,
    onlyContent,
    author
  }: {
    server: Pick<Server, 'onReset' | 'sessionEnded' | 'closed'> & {
      messageUI(
        target: MessageUITarget
      ): Pick<LiveMessageUIHandle, 'submit' | 'subscribe' | 'refresh' | 'edit' | 'setPending'>;
    };
    roomId: string;
    messageId: string;
    archived: boolean;
    onlyContent: boolean;
    author?: string;
  } = $props();

  let handle: ReturnType<typeof server.messageUI>;
  let region: HTMLElement;
  let display = $state.raw<MessageUIState>({ status: 'loading' });
  let pending = $state.raw<{ id: string; until: number; focus: boolean }>();
  let feedback = $state('');
  let announcement = $state('');
  let stale = false;
  let generation = 0;

  // Return focus only if the user has not moved to another control.
  async function restoreFocus(id: string) {
    const owner = region.querySelector<HTMLElement>(`[data-action-id="${CSS.escape(id)}"]`)?.dataset
      .ownerForm;
    const selector = `[data-form-id="${CSS.escape(owner ?? '')}"] :is(input,textarea,select,[role="radio"][tabindex="0"])`;
    const name = (node: Element) =>
      node.closest<HTMLElement>('[data-field-name]')?.dataset.fieldName;
    const previous = new Set(Array.from(region.querySelectorAll(selector), name));
    await tick();
    if (
      !region?.isConnected ||
      (document.activeElement !== document.body && !region.contains(document.activeElement))
    )
      return;
    if (owner) {
      const fields = Array.from(region.querySelectorAll<HTMLElement>(selector + ':enabled'));
      const target =
        fields.find((field) => field.closest('[aria-invalid="true"]')) ??
        fields.find((field) => !previous.has(name(field)));
      if (target) {
        target.focus();
        return;
      }
    }
    const button = region.querySelector<HTMLButtonElement>(
      `[data-action-id="${CSS.escape(id)}"] button:enabled`
    );
    (button ?? region).focus({ preventScroll: true });
  }

  function receive(next: MessageUIState) {
    const changed =
      display.status === 'available' &&
      (next.status !== 'available' || next.view.id !== display.view.id);
    if (changed) {
      const focused = region.contains(document.activeElement)
        ? document.activeElement?.closest<HTMLElement>('[data-action-id]')?.dataset.actionId
        : undefined;
      const id = focused ?? (pending?.focus ? pending.id : undefined);
      pending = undefined;
      if (next.status !== 'available' || !stale) feedback = '';
      stale = false;
      announcement = next.status === 'available' ? m('room.genui.updated') : '';
      if (id && next.status === 'available') void restoreFocus(id);
    }
    display = next;
  }

  onMount(() => {
    let stop: (() => void) | undefined;
    function mount() {
      if (server.sessionEnded || server.closed) return;
      handle = server.messageUI({ roomId, messageId });
      stop = handle.subscribe(receive);
    }
    mount();
    const off = server.onReset(({ privacy }) => {
      if (!privacy) return;
      stop?.();
      pending = undefined;
      feedback = '';
      display = { status: 'loading' };
      const current = ++generation;
      // All reset listeners must finish before obtaining a handle for the new session.
      queueMicrotask(() => {
        if (current === generation && region?.isConnected) mount();
      });
    });
    return () => {
      generation++;
      if (pending) handle.setPending();
      pending = undefined;
      off();
      stop?.();
    };
  });

  function finish(message: string) {
    if (pending?.focus) void restoreFocus(pending.id);
    pending = undefined;
    handle.setPending();
    feedback = message;
  }

  async function activate(id: string, values?: Record<string, string>) {
    if (archived || pending || display.status !== 'available' || display.pendingAction) return;
    const { view } = display;
    const click = { id, until: Date.now() + 5000, focus: region.contains(document.activeElement) };
    pending = click;
    handle.setPending(id);
    stale = false;
    feedback = '';
    announcement = '';
    try {
      // Publication is not acknowledgement. Wait for a replacement or timeout.
      if (values) await handle.submit(view, id, { values });
      else await handle.submit(view, id);
    } catch (error) {
      if (pending !== click) return;
      stale = error instanceof ConnectError && error.code === Code.FailedPrecondition;
      if (stale) finish(m('room.genui.changed'));
      else if (isNetworkError(error)) finish(m('room.genui.uncertain'));
      else
        finish(
          errorMessage(error instanceof ConnectError ? error : undefined, m('room.genui.uncertain'))
        );
    }
  }
</script>

<div
  bind:this={region}
  class={[
    'my-1 min-w-0 panel-shell border-message-border',
    display.status === 'available' && display.view.document.root.type === 'form'
      ? 'max-w-lg p-5'
      : 'max-w-prose p-3'
  ]}
  hidden={display.status === 'removed' || (display.status === 'loading' && !onlyContent)}
  role="group"
  aria-label={m('room.genui.label')}
  tabindex="-1"
>
  {#if display.status === 'available'}
    <GenUIRenderer
      {author}
      state={display}
      disabled={archived || !!pending || !!display.pendingAction}
      pending={pending?.id ?? display.pendingAction}
      edit={(form, field, value) => {
        feedback = '';
        handle.edit(form, field, value);
      }}
      {activate}
    />
    {#if pending}
      <Deadline at={pending.until} onreached={() => finish(m('room.genui.uncertain'))} />
    {/if}
  {:else if display.status === 'error'}
    <div class="flex flex-wrap items-center gap-2 text-sm text-muted">
      {loadErrorMessage(
        display.error instanceof ConnectError ? display.error : undefined,
        m('common.action_unavailable')
      )}
      <Button size="sm" variant="secondary" onclick={() => handle.refresh()}
        >{m('common.retry')}</Button
      >
    </div>
  {:else if display.status === 'loading'}
    {#if onlyContent}<span class="text-sm text-muted">{m('common.loading')}</span>{/if}
  {:else if display.status !== 'removed'}
    <span class="text-sm text-muted"
      >{m('room.genui.label')} · {m('common.action_unavailable')}</span
    >
  {/if}
  <div role="status" class={['text-sm text-muted', feedback && 'mt-2']}>
    {feedback}<span class="sr-only">{announcement}</span>
  </div>
</div>
