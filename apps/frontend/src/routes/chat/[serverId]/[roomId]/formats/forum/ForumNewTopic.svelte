<!--
@component
The new-topic page of a Forum room: a title field and the full message
composer. Posting starts a titled thread and opens the new topic. The title
and the body stay as a draft for this browser session when the viewer leaves
the page (FDR-070).
-->
<script lang="ts">
  import { Button, TextInput } from '$lib/ui/form';
  import type { Snippet } from 'svelte';
  import MessageComposer from '$lib/components/composer/MessageComposer.svelte';
  import { newTopicDraftKey } from '$lib/components/composer/draft.svelte';
  import type { RoomData } from '$lib/hooks/useRoomData.svelte';
  import { m } from '$lib/i18n/messages';
  import { createComposerContext } from '$lib/state/room';
  import { EmptyState } from '$lib/ui';
  import { normalizeTopicTitle, topicTitleError } from './topicTitle';

  let {
    roomId,
    roomData,
    canPost,
    canAttach,
    header,
    onPosted,
    onShowTopics
  }: {
    roomId: string;
    roomData: RoomData;
    /** The viewer may post root messages in the room. */
    canPost: boolean;
    canAttach: boolean;
    /** Room header from the shell. */
    header: Snippet;
    /** Open the new topic. */
    onPosted: (topicId: string) => void;
    onShowTopics: () => void;
  } = $props();

  createComposerContext();

  const titleKey = $derived(`${newTopicDraftKey(roomId)}:title`);

  function readTitleDraft(key: string): string {
    try {
      return sessionStorage.getItem(key) ?? '';
    } catch {
      return '';
    }
  }

  function writeTitleDraft(key: string, value: string): void {
    try {
      if (value) sessionStorage.setItem(key, value);
      else sessionStorage.removeItem(key);
    } catch {
      // The title draft is a convenience. Posting does not need it.
    }
  }

  // Load the saved title of the room. Input overrides it until the room changes.
  let title = $derived(readTitleDraft(titleKey));
  let titleError = $state<string | undefined>();

  function updateTitle(value: string): void {
    title = value;
    titleError = undefined;
    writeTitleDraft(titleKey, value);
  }

  const newTopic = {
    validateTitle: (): string | null => {
      const normalized = normalizeTopicTitle(title);
      titleError = topicTitleError(normalized);
      return titleError ? null : normalized;
    }
  };

  function posted(topicId: string | undefined): void {
    writeTitleDraft(titleKey, '');
    title = '';
    if (topicId) onPosted(topicId);
    else onShowTopics();
  }
</script>

<div class="flex min-h-0 min-w-0 flex-1 flex-col" data-testid="forum-new-topic">
  {@render header()}

  <div class="flex items-center px-4 py-2">
    <Button size="sm" variant="ghost" onclick={onShowTopics}>
      <span class="iconify icon-[uil--arrow-left] rtl:-scale-x-100" aria-hidden="true"></span>
      {m('room.forum.back_to_topics')}
    </Button>
  </div>

  {#if canPost}
    <div class="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto pt-2">
      <div class="px-4">
        <h2 class="mb-3 text-lg font-semibold text-text-top">{m('room.forum.new_topic_title')}</h2>
        <TextInput
          label={m('room.forum.title_label')}
          placeholder={m('room.forum.title_placeholder')}
          bind:value={() => title, updateTitle}
          error={titleError}
          maxlength={400}
          autofocus
          testid="forum-new-topic-title"
        />
      </div>
      <MessageComposer
        {roomId}
        {newTopic}
        {canAttach}
        variant="post"
        submitLabel={m('room.forum.create_topic')}
        autoFocus={false}
        placeholder={m('room.forum.body_placeholder')}
        slowModeSeconds={roomData.room.slowModeSeconds}
        slowModeNextPostAt={roomData.slowModeNextPostAt}
        slowModeBypassed={roomData.canManageRoom || roomData.canManageOthersMessage}
        onMessageSent={(event) => posted(event?.id)}
        onEscape={onShowTopics}
      />
    </div>
  {:else}
    <EmptyState icon="icon-[uil--lock]" title={m('room.forum.new_topic_title')}>
      <p>{m('room.forum.empty_body_read_only')}</p>
    </EmptyState>
  {/if}
</div>
