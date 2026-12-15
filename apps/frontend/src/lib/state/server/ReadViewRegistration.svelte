<!--
@component
Registers one visible reading surface in the server's read views while it is
mounted. Mount it while the surface shows and the viewer is signed in.
-->
<script lang="ts">
  import { onMount } from 'svelte';
  import type { ReadViewTarget } from './readViews';
  import { serverUi } from './serverUi';
  import { useServerScope } from './scope.svelte';

  let { roomId, threadRootId = null }: ReadViewTarget = $props();

  const scope = useServerScope();

  onMount(() => serverUi(scope.store).readViews.register({ roomId, threadRootId }));
</script>
