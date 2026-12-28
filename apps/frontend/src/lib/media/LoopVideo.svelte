<!--
@component

Plays a short MP4 as a muted, autoplaying loop without controls, like a GIF. Converted image
attachments, link-preview media, composer thumbnails, and the link-media viewer use it, so
they share one set of playback attributes. `data-autoloop` marks these videos for playback
retention and tests. Other attributes go to the `<video>` element.

**Props:**
- `src` - MP4 URL
- `onsourceerror` - Called when the source fails to load
-->
<script lang="ts">
  import type { HTMLVideoAttributes } from 'svelte/elements';

  let {
    src,
    onsourceerror,
    ...attributes
  }: HTMLVideoAttributes & {
    src: string;
    onsourceerror?: (event: Event) => void;
  } = $props();
</script>

<video {...attributes} autoplay loop muted playsinline data-autoloop>
  <source {src} type="video/mp4" onerror={onsourceerror} />
</video>
