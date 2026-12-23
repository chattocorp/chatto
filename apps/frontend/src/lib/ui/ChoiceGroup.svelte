<!--
@component

Standard one-of-many choice used in settings and dialogs. Shows each option as
a bordered row with an optional description. The owner applies the selected
value. Use `SegmentedControl` for short options that fit in one line.

The group is one Tab stop. The arrow keys select the next or previous option,
as in a native radio group.
-->
<script lang="ts" generics="T extends string | number">
  let {
    label,
    options,
    value,
    disabled = false,
    dense = false,
    onchange
  }: {
    /** Accessible name of the group. */
    label: string;
    options: readonly { value: T; label: string; description?: string }[];
    /** The selected value. No row is selected if no option has this value. */
    value: T | null | undefined;
    disabled?: boolean;
    /** Reduces the space between rows, for long lists and compact dialogs. */
    dense?: boolean;
    /** Called for each click or arrow key, also for a click on the selected row. */
    onchange: (value: T, event: MouseEvent) => void;
  } = $props();

  /** The option that Tab reaches: the selected one, or the first one without a selection. */
  const tabStop = $derived((options.find((option) => option.value === value) ?? options[0])?.value);

  function handleKeydown(event: KeyboardEvent & { currentTarget: HTMLButtonElement }): void {
    // Combinations such as Alt+Left belong to the browser.
    if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
    let step: number;
    if (event.key === 'ArrowDown' || event.key === 'ArrowRight') step = 1;
    else if (event.key === 'ArrowUp' || event.key === 'ArrowLeft') step = -1;
    else return;

    event.preventDefault();
    const rows = [...event.currentTarget.parentElement!.querySelectorAll('button')];
    const index = rows.indexOf(event.currentTarget) + step;
    const next = rows[(index + rows.length) % rows.length];
    next.focus();
    next.click();
  }
</script>

<div class={['flex flex-col', dense ? 'gap-1' : 'gap-2']} role="radiogroup" aria-label={label}>
  {#each options as option (option.value)}
    {@const selected = option.value === value}
    <button
      type="button"
      role="radio"
      aria-checked={selected}
      tabindex={option.value === tabStop ? 0 : -1}
      {disabled}
      onclick={(event) => onchange(option.value, event)}
      onkeydown={handleKeydown}
      class={[
        'option-row disabled:cursor-not-allowed disabled:opacity-50',
        selected && 'option-row-selected'
      ]}
    >
      <span
        class={['option-indicator rounded-full', selected && 'option-indicator-selected']}
        aria-hidden="true"
      >
        {#if selected}
          <span class="h-2 w-2 rounded-full bg-on-action"></span>
        {/if}
      </span>
      <span class="min-w-0">
        <span class={['block', selected && 'font-medium']}>{option.label}</span>
        {#if option.description}
          <span class="block text-sm text-muted select-text">{option.description}</span>
        {/if}
      </span>
    </button>
  {/each}
</div>
