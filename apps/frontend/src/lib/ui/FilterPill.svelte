<!-- @component A compact toggle for a filter. The caller owns selection and supplies a stable label. -->
<script lang="ts">
  import type { HTMLButtonAttributes } from 'svelte/elements';

  let {
    label,
    tone,
    selected,
    onclick,
    class: className
  }: {
    label: string;
    tone: 'success' | 'action' | 'neutral';
    selected: boolean;
    onclick: NonNullable<HTMLButtonAttributes['onclick']>;
    /** Layout utilities, such as the scroll margin inside a panel. */
    class?: string;
  } = $props();

  const idle = {
    success: 'pill-tint text-success hover:bg-success/15',
    action: 'pill-tint pill-action hover:bg-action/15',
    neutral: 'pill-neutral hover:bg-surface-strong'
  };
  const pressed = {
    success: 'bg-success text-on-success hover:bg-success/90',
    action: 'bg-action text-on-action hover:bg-action/90',
    neutral: 'bg-neutral-action text-on-neutral-action hover:bg-neutral-action-hover'
  };
</script>

<button
  type="button"
  class={[
    'btn btn-compact gap-1 motion-safe:active:scale-[0.96]',
    selected ? pressed[tone] : idle[tone],
    className
  ]}
  aria-pressed={selected}
  {onclick}
>
  {#if selected}
    <span class="iconify icon-[uil--check] size-4" aria-hidden="true"></span>
  {/if}
  {label}
</button>
