<script module lang="ts">
  import { defineMeta } from '@storybook/sveltekit';
  import ImageZoomControls from './ImageZoomControls.svelte';

  const { Story } = defineMeta({
    title: 'UI/Media/ImageZoomControls',
    component: ImageZoomControls,
    tags: ['autodocs']
  });
</script>

<Story name="Waiting for image" />
