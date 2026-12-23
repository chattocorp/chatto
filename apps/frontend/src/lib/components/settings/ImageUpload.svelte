<!--
@component

Upload and removal controls for one image, beside a preview that the owner
renders. Accepts a file from the picker or a drop, and rejects files that are
not images or are too large. The owner sends the requests and reports their
results.
-->
<script lang="ts">
  import type { Snippet } from 'svelte';
  import DropZoneOverlay from '$lib/dom/DropZoneOverlay.svelte';
  import { dropZone } from '$lib/dom/dropZone.svelte';
  import { m } from '$lib/i18n/messages';
  import { Button } from '$lib/ui/form';
  import { toast } from '$lib/ui/toast';

  const MAX_IMAGE_BYTES = 10 * 1024 * 1024;

  let {
    title,
    subject,
    description,
    dropSubtitle,
    uploadLabel,
    hasImage,
    pending = null,
    disabled = false,
    layout = 'beside',
    testid,
    preview,
    onupload,
    ondelete
  }: {
    /** Accessible name of the controls. */
    title: string;
    /** Whose image this is. Added to the accessible names. */
    subject?: string;
    description: string;
    dropSubtitle: string;
    /** Names the upload action, such as "Upload logo" or "Change logo". */
    uploadLabel: string;
    hasImage: boolean;
    /** The request that runs now. */
    pending?: 'upload' | 'delete' | null;
    /** Blocks both actions, also while `pending` is null. */
    disabled?: boolean;
    /** Where the controls are in relation to the preview. */
    layout?: 'beside' | 'below';
    testid: string;
    preview: Snippet;
    /** Called with an image of an accepted size. */
    onupload: (file: File) => void;
    ondelete: () => void;
  } = $props();

  let dragging = $state(false);
  const blocked = $derived(disabled || pending !== null);

  /** Without a subject, the visible text of a button is its name. */
  function buttonLabel(text: string): string | undefined {
    return subject ? `${text}: ${subject}` : undefined;
  }

  function upload(file: File | undefined): void {
    if (!file || blocked) return;
    if (!file.type.startsWith('image/')) {
      toast.error(m('ui.image_upload.invalid_type'));
    } else if (file.size > MAX_IMAGE_BYTES) {
      toast.error(m('ui.image_upload.too_large'));
    } else {
      onupload(file);
    }
  }

  let fileInput = $state<HTMLInputElement>();

  function handleChange(): void {
    const file = fileInput?.files?.[0];
    // Clear the input, so that the user can select the same file again.
    if (fileInput) fileInput.value = '';
    upload(file);
  }

  const imageDropZone = dropZone({
    onDrop: (files) => upload(files[0]),
    onDragStateChange: (value) => (dragging = value),
    acceptedTypes: ['image/*']
  });
</script>

<div
  class={['relative flex gap-4', layout === 'beside' ? 'items-start' : 'flex-col']}
  data-testid={testid}
  role="group"
  aria-label={subject ? `${title}: ${subject}` : title}
  {@attach imageDropZone}
>
  <DropZoneOverlay
    visible={dragging}
    title={m('ui.image_upload.drop_title')}
    subtitle={dropSubtitle}
  />

  {@render preview()}

  <div class="flex min-w-0 flex-col gap-3">
    <p class="text-sm text-muted">{description}</p>
    <div class="flex flex-wrap gap-2">
      <input
        type="file"
        accept="image/*"
        class="hidden"
        bind:this={fileInput}
        onchange={handleChange}
      />
      <Button
        onclick={() => fileInput?.click()}
        label={buttonLabel(uploadLabel)}
        loading={pending === 'upload'}
        disabled={blocked}
        loadingText={m('ui.image_upload.uploading')}
      >
        <span class="inline-flex items-center gap-2">
          <span class="iconify icon-[uil--image-upload]" aria-hidden="true"></span>
          {uploadLabel}
        </span>
      </Button>
      {#if hasImage}
        <Button
          variant="danger-secondary"
          onclick={ondelete}
          label={buttonLabel(m('ui.image_upload.remove'))}
          loading={pending === 'delete'}
          disabled={blocked}
          loadingText={m('ui.image_upload.removing')}
        >
          <span class="inline-flex items-center gap-2">
            <span class="iconify icon-[uil--trash-alt]" aria-hidden="true"></span>
            {m('ui.image_upload.remove')}
          </span>
        </Button>
      {/if}
    </div>
  </div>
</div>
