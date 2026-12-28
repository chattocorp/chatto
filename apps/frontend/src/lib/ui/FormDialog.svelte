<!--
@component

A dialog wrapping a `<form>`. Owns the form element, the submit handler,
and responsive submit and Cancel actions. Use this whenever a
modal dialog is collecting input — the submit button gets Enter-to-submit
for free and the boilerplate stays out of the calling component.
Below md the form becomes a sheet automatically; callers do not select a layout.

```svelte
<FormDialog
  bind:visible
  title="Create Room"
  submitLabel="Create"
  loading={isLoading}
  disabled={!name.trim()}
  error={submitError}
  onsubmit={handleSubmit}
  onclose={() => (visible = false)}
>
  <TextInput id="name" label="Name" bind:value={name} />
  <TextArea id="desc" label="Description" bind:value={description} />
</FormDialog>
```

The submit button's color follows `submitTone` (`action` by default; use
`danger` for destructive forms like "Delete account, type to confirm").
-->
<script lang="ts">
  import type { Snippet } from 'svelte';
  import { m } from '$lib/i18n/messages';
  import Dialog from './Dialog.svelte';
  import { Button, FormError } from './form';

  type SubmitTone = 'action' | 'warning' | 'danger';

  let {
    children,
    description,
    secondaryActions,
    overlays,
    visible = $bindable(false),
    title,
    titleContent,
    size = 'md',
    submitLabel = m('common.save'),
    submitTone = 'action',
    submitIcon = 'iconify icon-[uil--check]',
    submitLoadingText,
    cancelLabel = m('common.cancel'),
    cancelIcon = '',
    hideCancel = false,
    loading = false,
    disabled = false,
    error,
    onsubmit,
    oncloserequest,
    onclose
  }: {
    children: Snippet;
    /** Optional copy rendered above the form fields. */
    description?: Snippet;
    /**
     * Alternative actions that do not submit the form, such as removing the
     * record being edited. Use ordinary `type="button"` buttons.
     */
    secondaryActions?: Snippet;
    /**
     * Floating content that belongs to the dialog but must stay outside its
     * form, such as a picker popover whose buttons would otherwise submit it.
     * It renders inside the modal, so it stays interactive.
     */
    overlays?: Snippet;
    visible?: boolean;
    title: string;
    /** Rich visual title; title remains the plain-text fallback. */
    titleContent?: Snippet;
    size?: 'sm' | 'md' | 'lg';
    submitLabel?: string;
    /** Visual weight of the submit button. */
    submitTone?: SubmitTone;
    /**
     * Iconify class for the submit button. Defaults to a checkmark; pass an
     * action-specific icon for "Create" / "Delete" / "Connect" etc., or an
     * empty string to suppress.
     */
    submitIcon?: string;
    /** Optional override for the submit button label while `loading`. */
    submitLoadingText?: string;
    /** Hide the footer Cancel action while keeping normal dialog dismissal. */
    hideCancel?: boolean;
    cancelLabel?: string;
    /** Optional Iconify class for the cancel button. The quiet default has no icon. */
    cancelIcon?: string;
    loading?: boolean;
    /** Disables the submit button (e.g., when validation fails). */
    disabled?: boolean;
    /** Submission error to render below the form fields. */
    error?: string | null;
    onsubmit: (e: SubmitEvent) => void;
    /** Runs when dismissal starts, before the closing animation. */
    oncloserequest?: () => void;
    onclose: () => void;
  } = $props();

  function cancel(): void {
    oncloserequest?.();
    onclose();
  }

  function handleSubmit(e: SubmitEvent) {
    e.preventDefault();
    if (loading || disabled) return;
    onsubmit(e);
  }

  const submitVariant = $derived<'action' | 'warning' | 'danger'>(
    submitTone === 'danger' ? 'danger' : submitTone === 'warning' ? 'warning' : 'action'
  );

  // Link the description copy to the dialog (only when present) so screen
  // readers announce it on open.
  const formDialogId = $props.id();
  // The footer stays outside the scrollable form body. Associate its submit
  // button with this stable form ID to preserve native Enter-to-submit behavior.
  const formId = `${formDialogId}-form`;
  const descriptionId = `${formDialogId}-description`;
</script>

{#snippet dismissAction()}
  <Button type="button" variant="secondary" onclick={cancel} disabled={loading}>
    {#if cancelIcon}<span aria-hidden="true" class={cancelIcon}></span>{/if}
    {cancelLabel}
  </Button>
{/snippet}

<Dialog
  dismissAction={hideCancel ? undefined : dismissAction}
  bind:visible
  {title}
  {titleContent}
  {size}
  {secondaryActions}
  describedBy={description ? descriptionId : undefined}
  {oncloserequest}
  {onclose}
>
  <form id={formId} onsubmit={handleSubmit} class="flex flex-col gap-5">
    {#if description}
      <div id={descriptionId} class="text-muted">
        {@render description()}
      </div>
    {/if}

    {@render children()}

    {#if error}
      <FormError {error} />
    {/if}
  </form>
  {@render overlays?.()}

  {#snippet primaryAction()}
    <Button
      type="submit"
      form={formId}
      variant={submitVariant}
      {loading}
      loadingText={submitLoadingText}
      {disabled}
    >
      {#if submitIcon}<span aria-hidden="true" class={submitIcon}></span>{/if}
      {submitLabel}
    </Button>
  {/snippet}
</Dialog>
