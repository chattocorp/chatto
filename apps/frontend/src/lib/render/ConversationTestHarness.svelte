<script lang="ts">
  import type { Snippet } from 'svelte';
  import { provideRoomWording } from './roomWording';

  let { children }: { children: Snippet } = $props();
  provideRoomWording(() => true);
</script>

{@render children()}
