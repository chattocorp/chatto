<!--
  @component Shows a reply target's or thread root's author and text or attachment label.
  `kind="thread"` marks a channel echo of a thread reply that is not itself a reply.
-->
<script lang="ts">
  import type { Attachment } from 'svelte/attachments';
  import AccountName from '$lib/components/users/AccountName.svelte';
  import UserAvatar from '$lib/components/UserAvatar.svelte';
  import DeletedUserLabel from '$lib/components/DeletedUserLabel.svelte';
  import type { CallPresenceKind } from '$lib/state/server/activeCallRooms';
  import { m } from '$lib/i18n/messages';
  import type { MessageReplyPreview } from './messageEventModel';

  let {
    preview,
    kind = 'reply',
    compact = false,
    callPresence = null,
    onJump,
    authorMenu,
    onAuthorClick
  }: {
    preview: MessageReplyPreview;
    /** `reply` points to the replied-to message; `thread` points to the thread root. */
    kind?: 'reply' | 'thread';
    compact?: boolean;
    callPresence?: CallPresenceKind | null;
    onJump: () => void;
    authorMenu?: Attachment<HTMLButtonElement>;
    onAuthorClick?: (event: MouseEvent) => void;
  } = $props();

  const attachmentLabel = $derived.by(() => {
    switch (preview.attachmentSummary?.kind) {
      case 'image':
        return { text: m('message_preview.attachment_image'), icon: 'icon-[uil--image]' };
      case 'video':
        return { text: m('message_preview.attachment_video'), icon: 'icon-[uil--video]' };
      case 'audio':
        return { text: m('message_preview.attachment_audio'), icon: 'icon-[uil--volume]' };
      case 'file':
        return { text: m('message_preview.attachment_file'), icon: 'icon-[uil--file]' };
      case 'attachments':
        return {
          text: m('message_preview.attachments_count', { count: preview.attachmentSummary.count }),
          icon: 'icon-[uil--paperclip]'
        };
      default:
        return null;
    }
  });
  const jumpText = $derived(
    preview.body ??
      attachmentLabel?.text ??
      (preview.actor || preview.deleted
        ? m('room.message.meta.reply_preview_fallback')
        : preview.name)
  );
  const kindLabel = $derived(
    kind === 'thread' ? m('room.message.meta.from_thread') : m('room.message.meta.in_reply_to')
  );
  const jumpLabel = $derived(`${kindLabel} ${jumpText}`);
</script>

<!-- The row click is a pointer shortcut. Keyboard access comes from the nested jump button. -->
<!-- svelte-ignore a11y_no_static_element_interactions -->
<!-- svelte-ignore a11y_click_events_have_key_events -->
<div
  data-testid="reply-attribution"
  data-kind={kind}
  data-press-feedback
  title={kindLabel}
  class={[
    'group/reply relative flex min-w-0 cursor-pointer items-center gap-1.5 py-0.5 text-xs leading-none text-muted',
    compact ? '' : '-ms-[39px] ps-[39px]'
  ]}
  onclick={onJump}
  onmousedown={(event) => event.stopPropagation()}
>
  {#if compact}
    <span
      aria-hidden="true"
      class="h-3 w-5 shrink-0 rounded-ss-md border-s-2 border-t-2 border-surface-strong/30 transition-colors feedback-quick group-hover/reply:border-surface-strong/55"
    ></span>
  {:else}
    <span
      aria-hidden="true"
      class="absolute start-0 top-[11px] h-7 w-[39px] rounded-ss-md border-s-2 border-t-2 border-surface-strong/30 transition-colors feedback-quick group-hover/reply:border-surface-strong/55"
    ></span>
  {/if}

  {#if kind === 'thread'}
    <span class="inline-flex shrink-0 items-center gap-1" data-testid="reply-attribution-thread">
      <span aria-hidden="true" class="iconify icon-[uil--comment-alt-lines] shrink-0"></span>
      {kindLabel}
    </span>
  {/if}

  {#if preview.actor}
    <button
      type="button"
      data-testid="reply-attribution-author"
      {@attach authorMenu}
      ontouchstart={(event) => event.stopPropagation()}
      class="inline-flex max-w-[45%] min-w-0 shrink-0 cursor-pointer items-center gap-1 hover:underline"
      onclick={(event) => {
        event.stopPropagation();
        onAuthorClick?.(event);
      }}
    >
      <UserAvatar user={preview.actor} size="xs" />
      <AccountName name={preview.name} identity={preview.actor} class="font-medium" />
      {#if callPresence}
        <span
          class={[
            'iconify shrink-0 text-xs leading-none text-action',
            callPresence === 'video' ? 'icon-[uil--video]' : 'icon-[uil--phone]'
          ]}
          role="img"
          title={callPresence === 'video'
            ? m('room.sidebar.in_video_call')
            : m('room.sidebar.in_voice_call')}
          aria-label={callPresence === 'video'
            ? m('room.sidebar.in_video_call')
            : m('room.sidebar.in_voice_call')}
          data-testid={`user-call-presence-${callPresence}`}
        ></span>
      {/if}
    </button>
  {:else if preview.deleted}
    <strong class="max-w-[45%] shrink-0 truncate font-medium"><DeletedUserLabel /></strong>
  {/if}

  <button
    type="button"
    class="flex min-w-0 flex-1 cursor-pointer items-center gap-1 text-start hover:text-text"
    aria-label={jumpLabel}
    title={jumpLabel}
  >
    {#if attachmentLabel}
      <span aria-hidden="true" class={['iconify shrink-0', attachmentLabel.icon]}></span>
    {/if}
    <span class="min-w-0 truncate">{jumpText}</span>
  </button>
</div>
