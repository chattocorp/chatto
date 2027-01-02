<!-- @component Exercise the query-backed editor with a fixed server scope. -->
<script lang="ts">
  import { untrack } from 'svelte';
  import type { ServerScope } from '$lib/state/servers/scope.svelte';
  import { adminRoomLayout, type AdminRoomLayout } from '$lib/query/adminRoomLayout.svelte';
  import Editor from './AdminRoomLayoutEditor.svelte';

  let { scope, ready }: { scope: ServerScope; ready: (layout: AdminRoomLayout) => void } = $props();
  // reactive-escape-hatch: the fixture supplies one immutable scope per mount, like ServerScope.
  const initial = untrack(() => ({ scope, ready }));
  const layout = adminRoomLayout(initial.scope);
  initial.ready(layout);
</script>

<Editor {layout} serverSegment="-" />
