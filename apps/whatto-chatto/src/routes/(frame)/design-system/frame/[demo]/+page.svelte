<script lang="ts">
  import { DEMOS } from '$lib/design/demos';

  let { data } = $props();
  const Demo = $derived(DEMOS[data.demo]);
</script>

<svelte:head><title>{data.demo} · Chatto design system demo</title></svelte:head>

<!-- The tour page reads the height of this element. -->
<div id="demo" class="p-5 text-text sm:p-7"><Demo /></div>
