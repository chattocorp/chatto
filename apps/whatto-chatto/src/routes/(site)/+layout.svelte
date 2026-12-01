<script lang="ts">
  import '../../app.css';
  import CommandPalette from '$lib/shell/CommandPalette.svelte';
  import SiteFooter from '$lib/shell/SiteFooter.svelte';
  import SiteNav from '$lib/shell/SiteNav.svelte';

  let { children } = $props();
</script>

<SiteNav />
{@render children()}
<SiteFooter />
<CommandPalette />
