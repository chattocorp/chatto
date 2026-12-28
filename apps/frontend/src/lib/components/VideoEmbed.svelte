<!--
@component

Shows the YouTube or Vimeo player for a link preview. Loading the player connects
the browser to that service. Pass a youtube-nocookie.com URL, or a URL from
`vimeoEmbedUrl`, which sets Vimeo's Do Not Track option.
-->
<script lang="ts">
  import LinkPreviewFrame, { type LinkPreviewFrameActions } from './LinkPreviewFrame.svelte';

  const PERMISSIONS = {
    youtube:
      'accelerometer; autoplay; clipboard-write; encrypted-media; gyroscope; picture-in-picture',
    vimeo: 'fullscreen; picture-in-picture; encrypted-media'
  };

  let {
    provider,
    src,
    title,
    ...actions
  }: {
    provider: keyof typeof PERMISSIONS;
    src: string;
    title: string;
  } & LinkPreviewFrameActions = $props();
</script>

<LinkPreviewFrame testid="{provider}-embed" {...actions}>
  <iframe
    {src}
    {title}
    class="block aspect-video w-full preview-content"
    loading="lazy"
    allow={PERMISSIONS[provider]}
    allowfullscreen
  ></iframe>
</LinkPreviewFrame>
