<!--
@component
Curated accent choices. Samples retain their own palette colours.
The owner applies and saves changes.
-->
<script lang="ts">
  import { m } from '$lib/i18n/messages';
  import { accentColors, type AccentColor } from '$lib/state/userPreferences.svelte';
  import SwatchPicker from './SwatchPicker.svelte';

  let {
    value,
    onchange
  }: {
    value: AccentColor;
    onchange: (value: AccentColor) => void;
  } = $props();
</script>

<SwatchPicker
  label={m('settings.preferences.accent.title')}
  options={accentColors}
  optionLabel={(color) => m(`settings.preferences.accent.${color}`)}
  scope="data-accent"
  columns="grid-cols-3 @min-[44rem]:grid-cols-9"
  swatchClass="shimmer-hover bg-(--accent-strong) motion-reduce:before:animate-none"
  {value}
  {onchange}
/>
