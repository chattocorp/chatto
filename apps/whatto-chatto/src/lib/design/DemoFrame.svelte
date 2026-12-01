<script lang="ts">
  // One live demo: a page of this site that shows real components of the
  // Chatto web app, in an iframe. The iframe keeps the styles of the web app
  // apart from the styles of this site. The frame follows the appearance
  // settings of the tour and is as high as its content.
  import { applySettings, settings } from './settings.svelte';

  let { demo, title }: { demo: string; title: string } = $props();

  let frame = $state<HTMLIFrameElement>();
  let loaded = $state(false);
  let height = $state(240);

  // The frame page calls this before its first paint, so it never shows the
  // default theme first. See `(frame)/+layout.svelte`.
  $effect(() => {
    (window as Window & { whattoApplyDesign?: typeof applySettings }).whattoApplyDesign = (root) =>
      applySettings(root);
  });

  $effect(() => {
    const root = loaded ? frame?.contentDocument?.documentElement : null;
    if (root) applySettings(root, settings);
  });

  $effect(() => {
    const content = loaded ? frame?.contentDocument?.getElementById('demo') : null;
    const view = frame?.contentWindow as (Window & typeof globalThis) | null | undefined;
    if (!content || !view) return;
    // The observer must come from the window of the frame.
    const observer = new view.ResizeObserver(() => (height = content.offsetHeight));
    observer.observe(content);
    return () => observer.disconnect();
  });
</script>

<iframe
  bind:this={frame}
  src="/design-system/frame/{demo}"
  {title}
  loading="lazy"
  onload={() => (loaded = true)}
  style:height="{height}px"
  class="block w-full rounded-2xl shadow-lg transition-[height] duration-200"
></iframe>
