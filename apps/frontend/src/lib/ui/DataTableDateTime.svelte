<!--
@component

A date with its time below it, for a table cell. Neither line wraps, so a narrow
table keeps the date readable. The full date and time is the tooltip.
-->
<script lang="ts">
  import {
    formatDate,
    formatDateTime,
    formatMessageTime,
    type TimeFormatSettings
  } from '$lib/utils/formatTime';

  let { value, settings }: { value: Date | string; settings: TimeFormatSettings } = $props();
</script>

<time
  class="whitespace-nowrap"
  datetime={typeof value === 'string' ? value : value.toISOString()}
  title={formatDateTime(value, settings)}
>
  <span class="block">{formatDate(value, settings)}</span>
  <span class="block text-sm text-muted">{formatMessageTime(value, settings)}</span>
</time>
