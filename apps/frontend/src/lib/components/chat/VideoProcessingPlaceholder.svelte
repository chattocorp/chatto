<!-- @component A queued or processing video frame with shared loading fog and a visible status label. -->
<script lang="ts">
  import { LoadingFog } from '$lib/ui';

  let { label }: { label: string } = $props();
</script>

<div class="relative h-full w-full preview-content">
  <LoadingFog class="absolute inset-0 h-full w-full rounded-none" {label} />
  <span
    aria-hidden="true"
    class="pointer-events-none absolute start-3 bottom-3 rounded border border-border bg-background px-2.5 py-1.5 text-sm text-text"
  >
    {label}
  </span>
</div>
