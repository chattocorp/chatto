<script lang="ts">
  // The status of a record as a tinted chip. The colour says what the status
  // means for a reader: current, on trial, partly replaced, or history.
  import type { Tone } from '$lib/server/records';

  let { status, tone }: { status: string; tone: Tone } = $props();

  const TONES: Record<Tone, string> = {
    current: 'bg-ok/12 text-ok',
    trial: 'bg-accent/12 text-accent',
    partial: 'bg-warn/14 text-warn',
    retired: 'bg-panel text-dim',
    unknown: 'bg-panel text-dim'
  };
</script>

<span
  class="inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-[12px] font-medium whitespace-nowrap {TONES[
    tone
  ]}"
>
  <span class="size-1.5 rounded-full bg-current"></span>{status}
</span>
