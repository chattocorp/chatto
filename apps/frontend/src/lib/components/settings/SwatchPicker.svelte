<!--
@component
One-of-many choice that shows each option as a sample above its name, for
colours and similar visual settings. It uses native radio keyboard behaviour and
marks the selected option with a ring and a check. The owner applies and saves
changes. Use `ChoiceGroup` for options that need only text.
-->
<script lang="ts" generics="T extends string | number">
  import type { Snippet } from 'svelte';
  import type { ClassValue } from 'svelte/elements';

  let {
    label,
    options,
    value,
    optionLabel,
    scope,
    columns,
    swatchClass,
    compact = false,
    sample,
    onchange
  }: {
    /** Accessible name of the group. */
    label: string;
    options: readonly T[];
    value: T | null;
    /** Visible name of an option. */
    optionLabel: (option: T) => string;
    /** Attribute that gives each option its own palette. Its value is the option. */
    scope?: 'data-accent' | 'data-tone';
    /** Grid column classes. Container queries refer to the width of the picker. */
    columns: string;
    /** Surface of each swatch. */
    swatchClass: ClassValue;
    /** Use lower swatches with a smaller check. */
    compact?: boolean;
    /** Decorative content of each swatch. */
    sample?: Snippet<[T]>;
    onchange: (value: T) => void;
  } = $props();
  const groupName = $props.id();
</script>

<div class="@container">
  <fieldset class={['grid gap-x-3 gap-y-5', columns]}>
    <legend class="sr-only">{label}</legend>
    {#each options as option (option)}
      {@const selected = value === option}
      <label
        class="hover-lift-group relative flex min-w-0 cursor-pointer flex-col gap-2 rounded-lg"
        {...scope ? { [scope]: option } : {}}
      >
        <!-- Keep the native focus target inside its swatch when the page scrolls. -->
        <input
          type="radio"
          name={groupName}
          value={option}
          checked={selected}
          onchange={() => onchange(option)}
          class="peer sr-only start-1 top-1"
        />
        <span
          class={[
            'relative flex hover-lift overflow-hidden rounded-lg peer-focus-visible:outline-2 peer-focus-visible:outline-offset-4 peer-focus-visible:outline-text',
            compact ? 'h-16' : 'h-20',
            swatchClass,
            selected && 'ring-2 ring-text ring-offset-2 ring-offset-background'
          ]}
          aria-hidden="true"
        >
          {@render sample?.(option)}
          {#if selected}
            <span
              class={[
                'absolute flex items-center justify-center rounded-full bg-white text-black shadow-sm',
                compact ? 'end-1.5 bottom-1.5 size-5' : 'end-2 bottom-2 size-6'
              ]}
            >
              <span
                aria-hidden="true"
                class={['iconify icon-[uil--check]', compact ? 'text-sm' : 'text-base']}
              ></span>
            </span>
          {/if}
        </span>
        <span
          class={[
            'max-w-full text-center break-words trim-label-end',
            selected ? 'font-semibold text-text-top' : 'text-muted'
          ]}>{optionLabel(option)}</span
        >
      </label>
    {/each}
  </fieldset>
</div>
