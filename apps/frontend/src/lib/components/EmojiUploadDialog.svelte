<!-- @component The picker and server settings submit the same original image and optional crop. -->
<script lang="ts">
  import { onDestroy } from 'svelte';
  import { Code, ConnectError } from '@connectrpc/connect';
  import { createCustomEmojiAPI } from '@chatto/client/api/customEmojis';
  import { isReservedEmojiName } from '@chatto/client/messaging/emojiShortcodes';
  import type { CustomEmoji } from '@chatto/api-types/api/v1/custom_emojis_pb';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { userPreferences } from '$lib/state/userPreferences.svelte';
  import { FormDialog } from '$lib/ui';
  import { Checkbox, RangeField, TextInput } from '$lib/ui/form';
  import { m } from '$lib/i18n/messages';
  import { errorMessage } from '$lib/utils/errorMessage';
  import { captureMutationCompletion } from '$lib/navigation/mutationCompletion';
  let { replace, onclose }: { replace?: CustomEmoji; onclose: () => void } = $props();
  const scope = useServerScope();
  const uid = $props.id();
  let name = $state('');
  let suggested = '';
  let error = $state('');
  let busy = $state(false);
  let photo = $state.raw<{
    file: File;
    url: string;
    width: number;
    height: number;
    still: string;
  }>();
  let cropping = $state(false);
  let zoom = $state(100);
  let x = $state(50);
  let y = $state(50);
  let generation = 0;
  const nameError = $derived(
    replace || !name
      ? ''
      : !/^[a-zA-Z0-9_-]{2,64}$/.test(name)
        ? 'A–Z · a–z · 0–9 · _ · - (2–64)'
        : isReservedEmojiName(name) || scope.store.customEmojis.resolve(name)
          ? m('emoji.taken')
          : ''
  );
  const side = $derived(
    photo ? Math.max(1, Math.round((Math.min(photo.width, photo.height) * 100) / zoom)) : 0
  );
  const crop = $derived(
    cropping && photo
      ? {
          left: Math.round(((photo.width - side) * x) / 100),
          top: Math.round(((photo.height - side) * y) / 100),
          side
        }
      : undefined
  );
  function reset() {
    generation++;
    if (photo) URL.revokeObjectURL(photo.url);
    photo = undefined;
  }
  onDestroy(reset);
  async function select(file?: File) {
    if (!file || busy) return;
    reset();
    error = '';
    if (file.size > 2 * 1024 * 1024) {
      error = '≤ 2 MiB';
      return;
    }
    if (!/^image\/(png|jpeg|gif|webp)$/.test(file.type)) {
      error = m('server_settings.invalid_image');
      return;
    }
    const current = generation;
    const url = URL.createObjectURL(file);
    const image = new Image();
    image.src = url;
    try {
      await image.decode();
      if (generation !== current) return;
      const width = image.naturalWidth,
        height = image.naturalHeight;
      if (width > 2048 || height > 2048) {
        error = '≤ 2048 × 2048 px';
        return;
      }
      // Canvas captures the first GIF frame for reduced motion.
      const canvas = document.createElement('canvas');
      canvas.width = width;
      canvas.height = height;
      canvas.getContext('2d')?.drawImage(image, 0, 0);
      photo = {
        file,
        url,
        width,
        height,
        still: file.type === 'image/gif' ? canvas.toDataURL() : url
      };
      zoom = 100;
      x = y = 50;
      cropping = false;
      if (!name || name === suggested) {
        suggested = file.name
          .replace(/\.[^.]*$/, '')
          .replace(/[^A-Za-z0-9_-]+/g, '_')
          .slice(0, 64);
        name = suggested;
      }
    } catch {
      if (generation === current) error = m('server_settings.invalid_image');
    } finally {
      if (photo?.url !== url) URL.revokeObjectURL(url);
    }
  }
  function paste(event: ClipboardEvent) {
    const file = event.clipboardData?.files[0];
    if (file) {
      event.preventDefault();
      event.stopPropagation();
      void select(file);
    }
  }
  async function save() {
    if (!photo || busy || nameError || (!replace && !name)) return;
    const current = captureMutationCompletion(scope);
    const api = scope.connection.getAPI(createCustomEmojiAPI);
    const { file } = photo;
    const target = replace?.id;
    const submittedName = name;
    const submittedCrop = crop;
    busy = true;
    error = '';
    try {
      const image = new Uint8Array(await file.arrayBuffer());
      if (!current()) return;
      const input = {
        source: { image, filename: file.name, contentType: file.type },
        crop: submittedCrop
      };
      if (target) await api.replace(target, input);
      else await api.create(submittedName, input);
      if (current()) onclose();
    } catch (err) {
      if (!current()) return;
      const delay =
        err instanceof ConnectError &&
        err.code === Code.ResourceExhausted &&
        err.metadata.get('retry-after');
      error = delay
        ? m('emoji.wait', { seconds: delay })
        : err instanceof ConnectError && err.code === Code.AlreadyExists
          ? m('emoji.taken')
          : errorMessage(err);
    } finally {
      busy = false;
    }
  }
</script>

<svelte:window onpastecapture={paste} />
<FormDialog
  visible
  title={replace ? m('emoji.replace') : m('emoji.add')}
  loading={busy}
  disabled={!photo || !!nameError || (!replace && !name)}
  {error}
  onsubmit={save}
  {onclose}
>
  {#if replace}<strong>:{replace.display?.name}:</strong>{:else}
    <TextInput
      id={uid + '-name'}
      label={m('emoji.name')}
      bind:value={name}
      maxlength={64}
      required
      disabled={busy}
      error={nameError}
      oninput={() => (error = '')}
    />
  {/if}
  <label
    class="flex cursor-pointer flex-col items-center gap-2 rounded-lg border border-dashed border-border p-4 text-center text-sm focus-within:ring-2 hover:bg-surface"
    ondragover={(e) => {
      e.preventDefault();
      e.stopPropagation();
    }}
    ondrop={(e) => {
      e.preventDefault();
      e.stopPropagation();
      void select(e.dataTransfer?.files[0]);
    }}
  >
    <input
      type="file"
      class="sr-only"
      accept="image/png,image/jpeg,image/gif,image/webp"
      disabled={busy}
      onchange={(e) => {
        void select(e.currentTarget.files?.[0]);
        e.currentTarget.value = '';
      }}
    />
    <span aria-hidden="true" class="iconify icon-[uil--image-upload] text-2xl"></span>{m(
      'emoji.choose'
    )}
    <span class="text-muted">PNG · JPEG · WebP · GIF · ≤ 2 MiB · ≤ 2048 × 2048 px</span>
  </label>
  {#if photo}
    {@const src = userPreferences.reducedMotion ? photo.still : photo.url}
    {#snippet preview()}
      {#if photo}
        <span class="relative inline-block size-full overflow-hidden align-middle" dir="ltr">
          <img
            {src}
            alt=""
            class="absolute max-w-none object-contain outline-none"
            style:width={crop ? (photo.width / crop.side) * 100 + '%' : '100%'}
            style:height={crop ? (photo.height / crop.side) * 100 + '%' : '100%'}
            style:left={crop ? (-crop.left / crop.side) * 100 + '%' : '0'}
            style:top={crop ? (-crop.top / crop.side) * 100 + '%' : '0'}
          />
        </span>
      {/if}
    {/snippet}
    <div class="mx-auto size-32 rounded bg-surface">{@render preview()}</div>
    <div class="text-center">
      {m('emoji.sample')}
      <span class="inline-block size-[1.375em] align-middle">{@render preview()}</span>
    </div>
    <Checkbox id={uid + '-crop'} label={m('emoji.crop')} bind:checked={cropping} disabled={busy} />
    {#if cropping}
      <RangeField
        id={uid + '-zoom'}
        label={m('emoji.zoom')}
        min={100}
        max={500}
        bind:value={zoom}
        displayValue={zoom + '%'}
        disabled={busy}
      />
      {#if photo.width > side}<RangeField
          id={uid + '-x'}
          label="X"
          min={0}
          max={100}
          bind:value={x}
          displayValue={x + '%'}
          disabled={busy}
        />{/if}
      {#if photo.height > side}<RangeField
          id={uid + '-y'}
          label="Y"
          min={0}
          max={100}
          bind:value={y}
          displayValue={y + '%'}
          disabled={busy}
        />{/if}
    {/if}
  {/if}
</FormDialog>
