<!--
@component
Reply, edit, latest-thread, and Threading Mode context inside the message
composer. The text follows the draft's inset, with a quiet cancel control for
pointer and keyboard users. The latest-thread suggestion never blocks a send:
the draft goes to the room unless the user moves it to the thread.
-->
<script lang="ts">
  import AccountName from '$lib/components/users/AccountName.svelte';
  import type { AccountNameIdentity } from '@chatto/client/timeline/accountName';
  import { m } from '$lib/i18n/messages';
  import { CompactActionButton } from '$lib/ui';

  let {
    isConversation = false,
    latestThreadSuggestion = null,
    onopenlatestthread,
    threadsEncouraged = false,
    inReplyTo,
    replyDisplayName,
    replyIdentity,
    replyExcerpt,
    isEditing,
    expandedDraft,
    oncancelreply,
    oncanceledit
  }: {
    isConversation?: boolean;
    /** Thread root to suggest for the current room draft, if any. */
    latestThreadSuggestion?: string | null;
    /** Moves the draft into the suggested thread and opens it. */
    onopenlatestthread?: (threadRootEventId: string) => void;
    /** Note under a room reply that the room encourages threads. */
    threadsEncouraged?: boolean;
    inReplyTo?: string;
    replyDisplayName?: string;
    replyIdentity?: AccountNameIdentity;
    replyExcerpt?: string;
    isEditing: boolean;
    /** Match the draft's full-width layout when it grows beyond one line. */
    expandedDraft: boolean;
    oncancelreply: () => void;
    oncanceledit: () => void;
  } = $props();

  const rowClass = $derived([
    'relative flex min-w-0 items-center gap-2 ps-0.5 text-xs text-muted',
    !expandedDraft && '@min-[400px]/composer:ps-8.5'
  ]);
</script>

{#if latestThreadSuggestion}
  {@const threadRootEventId = latestThreadSuggestion}
  <div data-testid="latest-thread-hint" class={rowClass}>
    {@render rowIcon('icon-[uil--comment-alt-lines]')}
    <!-- Only the explanation truncates, so the action stays visible in narrow layouts. -->
    <span class="min-w-0 truncate">{m('composer.latest_thread_hint')}</span>
    <button
      type="button"
      class="shrink-0 cursor-pointer font-semibold link"
      onclick={() => onopenlatestthread?.(threadRootEventId)}
    >
      {m('composer.reply_in_latest_thread')}
    </button>
  </div>
{/if}

{#if inReplyTo && replyDisplayName}
  <div data-testid="reply-indicator" class={rowClass}>
    {@render rowIcon('icon-[uil--corner-up-left] rtl:-scale-x-100')}
    <span class="min-w-0 flex-1 truncate">
      {m('composer.replying_to')}
      <strong class="inline-flex max-w-full min-w-0 font-semibold"
        ><AccountName name={replyDisplayName} identity={replyIdentity} /></strong
      >
      {#if replyExcerpt}
        <bdi> · {replyExcerpt}</bdi>
      {/if}
    </span>
    {@render cancel(oncancelreply)}
  </div>
  {#if threadsEncouraged}
    <div data-testid="threads-encouraged-hint" class={rowClass}>
      <span class="min-w-0 flex-1"
        >{m(isConversation ? 'room.conversation.threads' : 'composer.threads_encouraged')}</span
      >
    </div>
  {/if}
{/if}

{#if isEditing}
  <div data-testid="edit-indicator" class={rowClass}>
    {@render rowIcon('icon-[uil--pen]')}
    <span class="min-w-0 flex-1">{m('composer.editing')}</span>
    {@render cancel(oncanceledit)}
  </div>
{/if}

{#snippet rowIcon(icon: string)}
  <span
    aria-hidden="true"
    class={[
      'iconify absolute start-1 hidden',
      icon,
      !expandedDraft && '@min-[400px]/composer:block'
    ]}
  ></span>
{/snippet}

{#snippet cancel(onclick: () => void)}
  <CompactActionButton
    label={m('common.cancel')}
    title={`Esc ${m('composer.esc_to_cancel')}`}
    {onclick}
    touchFriendly
  >
    <span aria-hidden="true" class="iconify icon-[uil--times]"></span>
  </CompactActionButton>
{/snippet}
