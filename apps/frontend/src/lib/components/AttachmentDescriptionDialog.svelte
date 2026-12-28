<!--
@component

Edits the description of an attachment, before or after its message is sent.
The owner stores the description and closes the dialog.
-->
<script lang="ts">
  import { untrack } from 'svelte';
  import { m } from '$lib/i18n/messages';
  import { FormDialog } from '$lib/ui';
  import { TextArea } from '$lib/ui/form';

  const MAX_LENGTH = 1000;

  let {
    initialDescription,
    loading = false,
    error = null,
    onsave,
    onclose
  }: {
    /** The description when the dialog opens. Later changes have no effect. */
    initialDescription: string;
    loading?: boolean;
    error?: string | null;
    /** Called only with a description that is not too long. */
    onsave: (description: string) => void;
    onclose: () => void;
  } = $props();

  const id = $props.id();
  // reactive-escape-hatch: the prop only seeds the draft; later changes must not replace the user's edits
  let description = $state(untrack(() => initialDescription));
  const tooLong = $derived(Array.from(description.trim()).length > MAX_LENGTH);

  function submit() {
    if (!loading && !tooLong) onsave(description);
  }
</script>

<FormDialog
  visible
  title={m('room.attachment.description_title')}
  {loading}
  disabled={tooLong}
  {error}
  onsubmit={submit}
  {onclose}
>
  <TextArea
    {id}
    label={m('room.attachment.description_label')}
    description={m('room.attachment.description_help')}
    rows={5}
    bind:value={description}
    error={tooLong ? m('room.attachment.description_too_long', { max: MAX_LENGTH }) : undefined}
  />
</FormDialog>
