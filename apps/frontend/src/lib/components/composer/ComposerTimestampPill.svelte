<!-- @component A timestamp token preview in the composer. It uses the viewer's time settings on the current server, or the browser defaults outside a server. -->
<script lang="ts">
  import { getLocale } from '$lib/i18n/runtime';
  import { createMessageTimestampPill } from '$lib/messageTimestamps';
  import { hasServerScope, useServerScope } from '$lib/state/servers/scope.svelte';
  import { timeFormatSettingsFor } from '$lib/utils/formatTime';

  let { epochSeconds }: { epochSeconds: number } = $props();
  const scope = hasServerScope() ? useServerScope() : undefined;
  const settings = $derived(timeFormatSettingsFor(scope?.store.currentUser.user?.settings));
</script>

<!-- Messages build the same pill, so the composer preview cannot drift from them. -->
<span
  class="contents"
  {@attach (element) => {
    element.replaceChildren(
      createMessageTimestampPill(document, epochSeconds, settings, getLocale(), 'span')
    );
  }}
></span>
