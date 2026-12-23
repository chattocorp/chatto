<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import { fn } from 'storybook/test';
  import ImageUpload from './ImageUpload.svelte';

  const { Story } = defineMeta({
    title: 'Features/Settings/ImageUpload',
    tags: ['autodocs'],
    component: ImageUpload,
    args: {
      title: 'Logo',
      description: 'Upload a logo. Images will be resized to 512x512 pixels.',
      dropSubtitle: 'Upload as logo',
      uploadLabel: 'Upload logo',
      hasImage: false,
      testid: 'image-upload',
      preview,
      onupload: fn(),
      ondelete: fn()
    }
  });
</script>

{#snippet preview()}
  <div
    class="flex size-24 shrink-0 items-center justify-center rounded-xl bg-surface text-5xl font-black text-muted"
  >
    C
  </div>
{/snippet}

<Story name="No image" />
<Story name="With an image" args={{ uploadLabel: 'Change logo', hasImage: true }} />
<Story name="Upload runs" args={{ hasImage: true, pending: 'upload' }} />
<Story name="Below the preview" args={{ hasImage: true, layout: 'below' }} />
