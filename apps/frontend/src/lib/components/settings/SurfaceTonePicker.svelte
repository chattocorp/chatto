<!--
@component
Curated surface tones for one theme. The owner shows the picker for the active
theme only. Each sample scopes its own `data-tone` and draws a small app mock-up
in the steps that theme uses, whatever theme is currently active.
The owner applies and saves changes.
-->
<script lang="ts">
  import { m } from '$lib/i18n/messages';
  import {
    surfaceTones,
    type EffectiveTheme,
    type SurfaceTone
  } from '$lib/state/userPreferences.svelte';
  import SwatchPicker from './SwatchPicker.svelte';

  let {
    theme,
    value,
    onchange
  }: {
    /** The theme whose tone this picker selects; samples always render in it. */
    theme: EffectiveTheme;
    value: SurfaceTone;
    onchange: (value: SurfaceTone) => void;
  } = $props();

  // Mirror the base contrast tokens in src/styles/themes.css for each theme.
  const colors = $derived(
    theme === 'dark'
      ? {
          background: 'bg-(--tone-900)',
          border: 'border-white/10',
          surface: 'bg-(--tone-800)',
          heading: 'bg-white',
          text: 'bg-(--tone-300)',
          muted: 'bg-(--tone-500)',
          accent: 'bg-(--accent-bright)'
        }
      : {
          background: 'bg-(--tone-100)',
          border: 'border-black/10',
          surface: 'bg-(--tone-200)',
          heading: 'bg-black',
          text: 'bg-(--tone-600)',
          muted: 'bg-(--tone-400)',
          accent: 'bg-(--accent-strong)'
        }
  );
</script>

<div data-tone-theme={theme}>
  <SwatchPicker
    label={m('settings.preferences.tone.title')}
    options={surfaceTones}
    optionLabel={(tone) => m(`settings.preferences.tone.${tone}`)}
    scope="data-tone"
    columns="grid-cols-3 @min-[36rem]:grid-cols-6"
    swatchClass={['border', colors.background, colors.border]}
    compact
    {value}
    {onchange}
  >
    {#snippet sample()}
      <span class={['w-1/4 shrink-0', colors.surface]}></span>
      <span class="flex min-w-0 flex-1 flex-col justify-center gap-1.5 px-2">
        <span class={['h-1.5 w-1/2 rounded-full', colors.heading]}></span>
        <span class={['h-1.5 w-4/5 rounded-full', colors.text]}></span>
        <span class={['h-1.5 w-3/5 rounded-full', colors.muted]}></span>
      </span>
      <span class={['absolute end-2 top-2 size-2 rounded-full', colors.accent]}></span>
    {/snippet}
  </SwatchPicker>
</div>
