<!--
@component

Compact metric card for countable operational facts. Use it for values that
benefit from quick comparison across a dashboard row. The tone communicates
the category or health of the metric; it is not decorative.
-->
<script lang="ts">
  type Color = 'action' | 'success' | 'warning' | 'danger';

  let {
    value,
    label,
    icon,
    color = 'action',
    subtitle,
    compact = false
  }: {
    value: string | number;
    label: string;
    icon: string;
    color?: Color;
    subtitle?: string;
    /** Fit dense metric grids and wrap long labels. On phones the value sits beside the label. */
    compact?: boolean;
  } = $props();

  const colorClasses: Record<Color, { bg: string; text: string }> = {
    action: { bg: 'bg-action/10', text: 'text-action' },
    success: { bg: 'bg-success/10', text: 'text-success' },
    warning: { bg: 'bg-warning/10', text: 'text-warning' },
    danger: { bg: 'bg-danger/10', text: 'text-danger' }
  };
</script>

<div
  class={[
    'flex min-w-0 flex-col panel-shell',
    compact
      ? 'gap-2 p-4 max-sm:flex-row max-sm:flex-wrap max-sm:items-center max-sm:justify-between max-sm:px-3 max-sm:py-2'
      : 'gap-3 p-5'
  ]}
>
  <div class="flex min-w-0 items-center gap-2.5">
    <div class={['flex shrink-0 rounded-md', compact ? '' : ['p-1.5', colorClasses[color].bg]]}>
      <span aria-hidden="true" class="{icon} text-lg {colorClasses[color].text}"></span>
    </div>
    <div class={['text-sm text-muted', compact ? 'wrap-anywhere' : 'truncate']}>{label}</div>
  </div>
  <div class="min-w-0">
    <div
      class={[
        'font-bold tabular-nums',
        compact ? 'text-xl wrap-anywhere' : 'truncate text-2xl sm:text-3xl'
      ]}
      title={String(value)}
    >
      <bdi>{value}</bdi>
    </div>
    {#if subtitle}
      <div
        class={['mt-0.5 text-xs text-muted', compact ? 'wrap-anywhere' : 'truncate']}
        title={subtitle}
      >
        {subtitle}
      </div>
    {/if}
  </div>
</div>
