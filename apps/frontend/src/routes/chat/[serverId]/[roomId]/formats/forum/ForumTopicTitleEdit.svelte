<!--
@component
The edit action of a Forum topic title, beside the title in the room header.
It opens a dialog with the title field: Enter saves, Escape or Cancel closes
without a change, and a validation or save error shows below the field. The
owner shows it only when the viewer may change the title (FDR-070).
-->
<script lang="ts">
  import { FormDialog } from '$lib/ui';
  import { TextInput } from '$lib/ui/form';
  import { m } from '$lib/i18n/messages';
  import { errorMessage } from '$lib/utils/errorMessage';
  import { topicTitleError, normalizeTopicTitle } from './topicTitle';

  let {
    title,
    onSave
  }: {
    /** Current title. */
    title: string;
    /** Save a normalized title. Rejects with the server error. */
    onSave: (title: string) => Promise<void>;
  } = $props();

  let editing = $state(false);
  let draft = $state('');
  let error = $state<string | undefined>();
  let saving = $state(false);

  function startEdit(): void {
    draft = title;
    error = undefined;
    editing = true;
  }

  async function save(): Promise<void> {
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

<button
  type="button"
  class="icon-action shrink-0 cursor-pointer"
  aria-label={m('room.forum.edit_title')}
  title={m('room.forum.edit_title')}
  onclick={startEdit}
  data-testid="forum-topic-title-edit"
>
  <span class="iconify icon-[uil--pen] text-base" aria-hidden="true"></span>
</button>

{#if editing}
  <FormDialog
    visible
    title={m('room.forum.edit_title')}
    submitLabel={m('room.forum.save_title')}
    loading={saving}
    onsubmit={() => void save()}
    onclose={() => (editing = false)}
  >
    <TextInput
      label={m('room.forum.title_label')}
      bind:value={draft}
      {error}
      maxlength={400}
      autofocus
      disabled={saving}
      testid="forum-topic-title-input"
    />
  </FormDialog>
{/if}
