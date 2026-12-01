<script lang="ts">
  // The layout of a design-system frame. It loads the stylesheet of the Chatto
  // web app, and no part of this site.
  import '../../frame.css';

  let { children } = $props();

  // Runs before the first paint. In the tour, the page that contains the
  // frame applies its appearance settings. A frame that is opened alone uses
  // the defaults of the web app and the colour scheme of the system.
  const boot = `<script>(() => {
    const root = document.documentElement;
    try {
      if (parent !== window && parent.whattoApplyDesign) return parent.whattoApplyDesign(root);
    } catch {}
    root.dataset.theme = matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
    root.dataset.accent = 'cyan';
    root.dataset.lightTone = root.dataset.darkTone = 'neutral';
    root.dataset.motion = 'full';
  })()<\/script>`;
</script>

<svelte:head>
  <meta name="robots" content="noindex" />
  <!-- A constant of this file, not content from a reader or a record. -->
  {@html boot}
</svelte:head>

{@render children()}
