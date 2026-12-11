<!--
@component

Message-level actions that wrap below the editor in narrow composer containers.
Formatting commands live in `ComposerFormattingToolbar`.
-->
<script lang="ts">
  import { CompactActionButton } from '$lib/ui';
  import { Button } from '$lib/ui/form';
  import { m } from '$lib/i18n/messages';
  import ComposerTimestampPicker from './ComposerTimestampPicker.svelte';
  import ComposerEmojiPicker from './ComposerEmojiPicker.svelte';
  import type { TimeFormatSettings } from '$lib/utils/formatTime';
  import type { ComposerEditorApi } from './editorTypes';
  import { usesAppleShortcutModifier } from '$lib/utils/platformShortcuts';

  let {
    serverId,
    editorApi,
    inputDisabled,
    canAttach,
    isEditing,
    canSubmit,
    fileInputElement,
    timeSettings,
    showCreateThread = false,
    createThread = false,
    createThreadRequired = false,
    onToggleCreateThread = () => {},
    showAlsoSendToChannel = false,
    echoToConversation = false,
    alsoSendToChannel = false,
    onToggleAlsoSendToChannel = () => {},
    submitLabel,
    onCancel,
    onsubmit
  }: {
    serverId: string;
    editorApi: ComposerEditorApi | null;
    inputDisabled: boolean;
    canAttach: boolean;
    isEditing: boolean;
    canSubmit: boolean;
    fileInputElement?: HTMLInputElement;
    /** The viewer's time zone and clock, for the timestamp picker. */
    timeSettings?: TimeFormatSettings;
    showCreateThread?: boolean;
    createThread?: boolean;
    createThreadRequired?: boolean;
    onToggleCreateThread?: () => void;
    showAlsoSendToChannel?: boolean;
    echoToConversation?: boolean;
    alsoSendToChannel?: boolean;
    onToggleAlsoSendToChannel?: () => void;
    /**
     * Show a labeled primary send button, such as "Create topic", in place of
     * the icon, with the Cmd/Ctrl+Enter send shortcut as a hint before it.
     */
    submitLabel?: string;
    /** Show a Cancel button before the labeled send button. */
    onCancel?: () => void;
    onsubmit: () => void;
  } = $props();

  // A labeled send button belongs to a post, which sends with Cmd/Ctrl+Enter.
  // Key names stay unlocalized, as in the keyboard shortcut help.
  const sendShortcut = `${usesAppleShortcutModifier() ? '⌘' : 'Ctrl'}+Enter`;
</script>

<div
  class="flex min-w-0 flex-wrap items-center justify-end gap-1 @min-[400px]/composer:shrink-0 @min-[400px]/composer:flex-nowrap @min-[400px]/composer:compact-density:mb-1"
  data-testid="composer-action-toolbar"
>
  <div class="flex max-w-full flex-wrap items-center justify-end gap-0.5">
    {#if !isEditing && canAttach}
      <CompactActionButton
        touchFriendly
        label={m('composer.attach_file')}
        type="button"
        onclick={() => fileInputElement?.click()}
        disabled={inputDisabled}
        title={m('composer.attach_file')}
      >
        <span aria-hidden="true" class="iconify icon-[uil--image-upload] text-[15px]"></span>
      </CompactActionButton>
    {/if}

    <ComposerEmojiPicker {serverId} disabled={inputDisabled} {editorApi} />
    <ComposerTimestampPicker disabled={inputDisabled} {editorApi} {timeSettings} />
  </div>

  <div
    class="flex max-w-full flex-wrap items-center justify-end gap-0.5 @min-[400px]/composer:flex-nowrap"
  >
    {#if showCreateThread}
      <CompactActionButton
        touchFriendly
        label={`${m('composer.thread_label')}: ${m('composer.post_as_thread')}`}
        type="button"
        onpointerdown={(event) => event.preventDefault()}
        onclick={onToggleCreateThread}
        disabled={inputDisabled || createThreadRequired}
        aria-pressed={createThread}
        title={m('composer.post_as_thread')}
        class={[
          '@min-[560px]/composer:gap-1',
          inputDisabled && 'opacity-50',
          createThread ? 'bg-action/10 text-action' : 'text-muted'
        ]}
      >
        <span aria-hidden="true" class="iconify icon-[uil--comment-alt-lines] text-[15px]"></span>
        <span class="hidden @min-[560px]/composer:inline">{m('composer.thread_label')}</span>
      </CompactActionButton>
    {/if}

    {#if showAlsoSendToChannel}
      <CompactActionButton
        touchFriendly
        label={`${m('composer.echo_label')}: ${m(
          echoToConversation
            ? 'composer.also_send_to_conversation'
            : 'composer.also_send_to_channel'
        )}`}
        type="button"
        onpointerdown={(event) => event.preventDefault()}
        onclick={onToggleAlsoSendToChannel}
        disabled={inputDisabled}
        aria-pressed={alsoSendToChannel}
        title={m(
          echoToConversation
            ? 'composer.also_send_to_conversation'
            : 'composer.also_send_to_channel'
        )}
        class={[
          '@min-[560px]/composer:gap-1',
          alsoSendToChannel ? 'bg-action/10 text-action' : 'text-muted'
        ]}
      >
        <span aria-hidden="true" class="iconify icon-[uil--megaphone] text-[15px]"></span>
        <span class="hidden @min-[560px]/composer:inline">{m('composer.echo_label')}</span>
      </CompactActionButton>
    {/if}
    {#if submitLabel}
      <!-- One base text size for the hint and both buttons in this row. -->
      <span
        class="hidden px-2 text-muted @min-[560px]/composer:inline"
        data-testid="composer-send-shortcut-hint"
        >{m('composer.send_shortcut_hint', { shortcut: sendShortcut })}</span
      >
      {#if onCancel}
        <Button variant="secondary" onclick={onCancel}>{m('common.cancel')}</Button>
      {/if}
      <Button onclick={onsubmit} disabled={!canSubmit}>{submitLabel}</Button>
    {:else}
      <CompactActionButton
        touchFriendly
        label={`${m('composer.send_label')}: ${m('composer.send')}`}
        type="button"
        onpointerdown={(event) => event.preventDefault()}
        onclick={onsubmit}
        disabled={!canSubmit}
        class="@min-[560px]/composer:gap-1"
        title={m('composer.send')}
      >
        <span aria-hidden="true" class="iconify icon-[uil--telegram-alt] text-[15px]"></span>
        <span class="hidden @min-[560px]/composer:inline">{m('composer.send_label')}</span>
      </CompactActionButton>
    {/if}
  </div>
</div>
