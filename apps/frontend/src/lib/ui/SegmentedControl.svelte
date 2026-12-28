<!--
@component

A compact one-of-many mode switch. Use this for alternate views, filters, and
sort modes that belong together, such as “All / Unread” or
“Most relevant / Newest”. Native radio inputs provide keyboard navigation and
selection semantics; the surrounding pill presents the options as one control.

Labels are never truncated. When the options do not fit, the track scrolls
sideways and keeps the selected option in view.

Use `Checkbox` instead when choices can be toggled independently.
Place adjacent filters directly in `segmented-control-group` to fill each row
when the controls wrap.
-->
<script lang="ts" generics="T extends string | number">
  import type { Attachment } from 'svelte/attachments';
  import type { ClassValue } from 'svelte/elements';

  let {
    label,
    options,
    value,
    onchange,
    disabled = false,
    class: className
  }: {
    /** Accessible name for the group. */
    label: string;
    options: ReadonlyArray<{ value: T; label: string; disabled?: boolean }>;
    value: T;
    onchange: (value: T) => void;
    disabled?: boolean;
    /** Layout-only classes such as responsive visibility or width. */
    class?: ClassValue;
  } = $props();

  const controlId = $props.id();
  const groupName = `segmented-control-${controlId}`;

  function selectedIndicator(_selectedValue: T): Attachment<HTMLDivElement> {
    return (node) => {
      let frame = 0;

      function update() {
        cancelAnimationFrame(frame);
        frame = requestAnimationFrame(() => {
          const selectedLabel = node
            .querySelector<HTMLInputElement>('input:checked')
            ?.closest<HTMLElement>('label');
          if (!selectedLabel) return;

          const controlBounds = node.getBoundingClientRect();
          const labelBounds = selectedLabel.getBoundingClientRect();
          const scrollLeft = node.scrollLeft;
          node.style.setProperty(
            '--segmented-indicator-x',
            `${labelBounds.left - controlBounds.left - node.clientLeft + scrollLeft}px`
          );
          node.style.setProperty('--segmented-indicator-width', `${labelBounds.width}px`);
          node.dataset.indicatorReady = 'true';

          // Scroll only the track. `scrollIntoView` can also move the page.
          const inset = parseFloat(getComputedStyle(node).paddingLeft) + node.clientLeft;
          const before = controlBounds.left + inset - labelBounds.left;
          const after = labelBounds.right - (controlBounds.right - inset);
          if (before > 0) node.scrollLeft = scrollLeft - before;
          else if (after > 0) node.scrollLeft = scrollLeft + after;
        });
      }

      const resizeObserver = new ResizeObserver(update);
      resizeObserver.observe(node);
      node.querySelectorAll('label').forEach((label) => resizeObserver.observe(label));
      update();

      return () => {
        cancelAnimationFrame(frame);
        resizeObserver.disconnect();
      };
    };
  }
</script>

<!-- A normal flex box gives the options and indicator the same content box.
     Fieldset's anonymous content box prevents their percentage heights from filling the track. -->
<div
  role="radiogroup"
  aria-label={label}
  aria-disabled={disabled || undefined}
  class={[
    'group/segmented relative inline-flex h-10 w-fit max-w-full min-w-0 [scrollbar-width:none] items-center gap-1 overflow-x-auto overscroll-x-contain segmented-track p-1 [&::-webkit-scrollbar]:hidden',
    className
  ]}
  {@attach selectedIndicator(value)}
>
  <span
    aria-hidden="true"
    class="pointer-events-none absolute inset-y-1 left-0 [width:var(--segmented-indicator-width,0px)] [transform:translateX(var(--segmented-indicator-x,0px))] segmented-selection opacity-0 transition-[width,transform,opacity] duration-[var(--motion-duration-pane)] ease-[var(--ease-out-expo)] group-data-[indicator-ready=true]/segmented:opacity-100 motion-reduce:transition-none"
  ></span>

  {#each options as option (option.value)}
    <label class="relative flex h-full shrink-0 cursor-pointer rounded-lg">
      <input
        class="peer absolute inset-0 z-20 m-0 h-full w-full cursor-pointer appearance-none rounded-full opacity-0 disabled:cursor-not-allowed"
        type="radio"
        name={groupName}
        value={String(option.value)}
        checked={value === option.value}
        disabled={disabled || option.disabled}
        onchange={() => onchange(option.value)}
      />
      <span
        class={[
          'relative z-10 inline-flex h-full min-w-10 items-center justify-center rounded-lg px-3 text-sm font-medium text-muted transition-[background-color,color] feedback-quick peer-checked:bg-[var(--segmented-fill)] peer-checked:text-text-top group-data-[indicator-ready=true]/segmented:peer-checked:bg-transparent peer-focus-visible:outline-2 peer-focus-visible:outline-offset-2 peer-focus-visible:outline-action peer-disabled:cursor-not-allowed peer-disabled:opacity-60 peer-[:not(:checked):hover]:bg-surface-emphasized/50 peer-[:not(:checked):hover]:text-text'
        ]}
      >
        <span class="whitespace-nowrap">{option.label}</span>
      </span>
    </label>
  {/each}
</div>
