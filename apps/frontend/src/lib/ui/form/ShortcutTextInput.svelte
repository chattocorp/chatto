<!--
@component

A `TextInput` that claims a Command/Control shortcut, advertises the matching
platform hint in its placeholder, and selects the existing value when focused
by that shortcut. Use for high-frequency filters and search fields where
typing should immediately replace the current query. Touch-only devices do not
show the hint.
-->
<script lang="ts">
  import { onMount } from 'svelte';
  import type { HTMLInputAttributes } from 'svelte/elements';
  import { MediaQuery } from 'svelte/reactivity';
  import { TOUCH_ONLY_QUERY } from '$lib/utils/inputMediaQueries';
  import {
    bindingText,
    shortcutProps,
    shortcutPreferences
  } from '$lib/state/shortcutPreferences.svelte';
  import TextInput from './TextInput.svelte';
  import KeyboardShortcut from '$lib/components/KeyboardShortcut.svelte';

  let {
    shortcutKey,
    label,
    id,
    testid,
    value = $bindable(''),
    placeholder,
    error,
    description,
    required = false,
    labelHidden = false,
    disabled = false,
    autocomplete,
    minlength,
    maxlength,
    leadingIcon,
    trailingText,
    onkeydown,
    oninput
  }: {
    /** The key pressed with Command on Apple platforms or Control elsewhere. */
    shortcutKey: string;
    label: string;
    id: string;
    testid?: string;
    value?: string;
    placeholder?: string;
    error?: string;
    description?: string;
    required?: boolean;
    labelHidden?: boolean;
    disabled?: boolean;
    autocomplete?: HTMLInputAttributes['autocomplete'];
    minlength?: number;
    maxlength?: number;
    leadingIcon?: string;
    trailingText?: string;
    onkeydown?: (event: KeyboardEvent) => void;
    oninput?: (event: Event) => void;
  } = $props();

  let mounted = $state(false);
  const touchOnly = new MediaQuery(TOUCH_ONLY_QUERY, false);
  const chord = $derived(
    shortcutKey === '/' ? shortcutPreferences.bindings.search : `CommandOrControl+${shortcutKey}`
  );
  const shortcutHint = $derived(
    mounted && !touchOnly.current && bindingText(chord).replace('Ctrl+', 'Ctrl-').replace('⌘+', '⌘')
  );
  const placeholderWithShortcut = $derived(
    `${placeholder ?? ''}${shortcutHint ? `${placeholder ? ' ' : ''}(${shortcutHint})` : ''}`
  );

  onMount(() => {
    mounted = true;
  });

  function inputForShortcut(): HTMLInputElement | null {
    const element = document.getElementById(id);
    return element instanceof HTMLInputElement ? element : null;
  }

  function focusInput() {
    const inputElement = inputForShortcut();
    inputElement?.focus();
    inputElement?.select();
  }
</script>

<KeyboardShortcut
  {...shortcutProps(chord)}
  capture={false}
  description={label}
  when={() => !!inputForShortcut() && !inputForShortcut()?.disabled}
  ontrigger={focusInput}
/>

<TextInput
  {label}
  {id}
  {testid}
  bind:value
  {error}
  {description}
  {required}
  {labelHidden}
  {disabled}
  {autocomplete}
  {minlength}
  {maxlength}
  {leadingIcon}
  {trailingText}
  {onkeydown}
  {oninput}
  placeholder={placeholderWithShortcut}
/>
