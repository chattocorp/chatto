<!--
@component
The large title of a Forum topic, at the top of its opening post. When the
viewer may change it, an edit button opens an inline editor: Enter saves,
Escape cancels, and a validation error shows below the field.
-->
<script lang="ts">
  import { m } from '$lib/i18n/messages';
  import TextInput from '$lib/ui/form/TextInput.svelte';
  import { errorMessage } from '$lib/utils/errorMessage';
  import { topicTitleError, normalizeTopicTitle } from './topicTitle';

  let {
    title,
    canEdit,
    onSave
  }: {
    /** Current title. Null while the opening post loads or when no title is available. */
    title: string | null;
    /** The viewer may change the title (root edit rights or `message.manage`). */
    canEdit: boolean;
    /** Save a normalized title. Rejects with the server error. */
    onSave: (title: string) => Promise<void>;
  } = $props();

  let editing = $state(false);
  let draft = $state('');
  let error = $state<string | undefined>();
  let saving = $state(false);

  function startEdit(): void {
    draft = title ?? '';
    error = undefined;
    editing = true;
  }

  function cancel(): void {
    editing = false;
    error = undefined;
  }

  async function save(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    const next = normalizeTopicTitle(draft);
    const invalid = topicTitleError(next);
    if (invalid) {
      error = invalid;
      return;
    }
    if (next === title) {
      editing = false;
      return;
    }
    saving = true;
    try {
      await onSave(next);
      editing = false;
    } catch (saveError) {
      error = errorMessage(saveError, m('room.forum.update_title_failed'));
    } finally {
      saving = false;
    }
  }
</script>

{#if editing}
  <form class="flex items-start gap-2" onsubmit={save} data-testid="forum-topic-title-form">
    <div class="min-w-0 flex-1">
      <TextInput
        label={m('room.forum.title_label')}
        labelHidden
        bind:value={draft}
        {error}
        maxlength={400}
        autofocus
        disabled={saving}
        testid="forum-topic-title-input"
        onkeydown={(event) => {
          if (event.key === 'Escape') {
            event.preventDefault();
            event.stopPropagation();
            cancel();
          }
        }}
      />
    </div>
    <button
      type="submit"
      class="mt-1 icon-action"
      disabled={saving}
      aria-label={m('room.forum.save_title')}
      title={m('room.forum.save_title')}
    >
      <span class="iconify icon-[uil--check] text-lg" aria-hidden="true"></span>
    </button>
    <button
      type="button"
      class="mt-1 icon-action"
      disabled={saving}
      aria-label={m('common.cancel')}
      title={m('common.cancel')}
      onclick={cancel}
    >
      <span class="iconify icon-[uil--times] text-lg" aria-hidden="true"></span>
    </button>
  </form>
{:else}
  <div class="flex min-w-0 items-start gap-2">
    <h1
      class="min-w-0 flex-1 text-2xl leading-tight font-semibold break-words text-text-top"
      data-testid="forum-topic-title"
    >
      <bdi dir="auto">{title ?? ''}</bdi>
    </h1>
    {#if canEdit && title !== null}
      <button
        type="button"
        class="icon-action shrink-0"
        aria-label={m('room.forum.edit_title')}
        title={m('room.forum.edit_title')}
        onclick={startEdit}
        data-testid="forum-topic-title-edit"
      >
        <span class="iconify icon-[uil--pen] text-base" aria-hidden="true"></span>
      </button>
    {/if}
  </div>
{/if}
