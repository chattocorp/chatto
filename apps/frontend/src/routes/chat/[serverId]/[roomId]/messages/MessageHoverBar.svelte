<!--
@component

Quick actions toolbar that appears on hover at the upper inline-end of a message.
Shows quick reaction emoji and action icons (reply, edit, more menu) inline.
Hover-capable input only; pure touch devices use the long-press action sheet instead.

Receives the same bound message-action model as the context menu and touch
sheet, plus toolbar-only controls for opening those surfaces.
-->
<script lang="ts">
  import { m } from '$lib/i18n/messages';
  import { recentChoices, usePickerSource } from '$lib/emojiChoices';
  import EmojiChoiceImage from '$lib/components/EmojiChoiceImage.svelte';
  import { getRecentEmojis } from '$lib/state/recentEmojis.svelte';
  import type { MessageActionModel } from './messageActionModel';

  let {
    action,
    forceVisible = false,
    onOpenEmojiPicker,
    onOpenMenu
  }: {
    action: MessageActionModel;
    forceVisible?: boolean;
    onOpenEmojiPicker?: (e: MouseEvent) => void;
    onOpenMenu?: (e: MouseEvent) => void;
  } = $props();

  const recentEmojis = $derived(getRecentEmojis(action.serverId));
  const source = usePickerSource();
  const quickReactions = $derived(
    recentChoices(recentEmojis.quickReactions, source(action.serverId))
  );

  const hasActions = $derived(
    !!action.replyInRoom || !!action.replyThread || action.canEdit || !!onOpenMenu
  );
</script>

{#snippet iconButton(
  label: string,
  icon: string,
  onclick: (event: MouseEvent) => void,
  mirrorInRtl = false
)}
  <button
    class="flex h-7 w-7 cursor-pointer items-center justify-center rounded text-muted transition-[background-color,color,scale] feedback-quick hover:bg-surface-hover hover:text-text active:scale-[0.96]"
    {onclick}
    aria-label={label}
  >
    <span aria-hidden="true" class={['iconify text-base', icon, mirrorInRtl && 'rtl:-scale-x-100']}
    ></span>
  </button>
{/snippet}

<div
  class={[
    'invisible absolute end-0 bottom-full z-10 mb-[-6px] hidden flex-row gap-0.5 rounded-t-md rounded-b-none border border-b-0 border-border bg-surface p-0.5 hover-actions:flex',
    'focus-within:visible hover-actions:group-hover:visible'
  ]}
  class:!visible={forceVisible}
  role="toolbar"
  tabindex="-1"
  aria-label={m('room.message.actions.toolbar')}
  onmousedown={(e) => {
    e.preventDefault();
    e.stopPropagation();
  }}
>
  {#if action.canReact}
    <div class="flex items-center menu-section-sm">
      {#each quickReactions as entry (entry.name)}
        {@const emoji = entry.name}
        <button
          class="flex h-7 w-7 cursor-pointer items-center justify-center rounded text-base transition-[background-color,scale] feedback-quick hover:bg-surface-hover active:scale-[0.96]"
          onclick={() => action.toggleReaction(emoji)}
          aria-label={action.hasReacted(emoji)
            ? m('room.message.actions.remove_reaction', { emoji })
            : m('room.message.actions.react_with', { emoji })}
        >
          {#if entry.custom}<EmojiChoiceImage
              custom={entry.custom}
              name={entry.name}
            />{:else}{emoji}{/if}
        </button>
      {/each}
      {#if onOpenEmojiPicker}
        {@render iconButton(
          m('room.message.actions.more_reactions'),
          'icon-[uil--smile]',
          onOpenEmojiPicker
        )}
      {/if}
    </div>
  {/if}

  {#if hasActions}
    <div class="flex items-center menu-section-sm">
      {#if action.replyInRoom}
        {@render iconButton(
          action.replyInRoomLabel,
          'icon-[uil--corner-up-left]',
          action.replyInRoom,
          true
        )}
      {/if}
      {#if action.replyThread}
        {@render iconButton(
          action.replyThreadLabel,
          'icon-[uil--comment-alt-lines]',
          action.replyThread
        )}
      {/if}
      {#if action.canEdit}
        {@render iconButton(m('room.message.actions.edit'), 'icon-[uil--pen]', action.edit)}
      {/if}
      {#if onOpenMenu}
        {@render iconButton(m('room.message.actions.more'), 'icon-[uil--ellipsis-v]', onOpenMenu)}
      {/if}
    </div>
  {/if}
</div>
