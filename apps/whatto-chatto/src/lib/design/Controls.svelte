<script lang="ts">
  // The controls of the tour: the appearance settings of the Chatto web app.
  // A change restyles each live demo on the page.
  import { ACCENTS, DEFAULTS, settings, TONES } from './settings.svelte';

  // The frames start in the colour scheme of this site.
  $effect(() => {
    if (window.matchMedia('(prefers-color-scheme: dark)').matches) settings.theme = 'dark';
  });

  const label = 'text-dim caps text-[10.5px]';
</script>

<div
  class="bg-raised/90 z-30 md:sticky md:top-[4.5rem] flex flex-wrap items-center gap-x-6 gap-y-3 rounded-2xl px-5 py-3.5 shadow-xl backdrop-blur-xl"
  role="group"
  aria-label="Appearance of the demos"
>
  <div class="flex items-center gap-2.5">
    <span class={label}>Theme</span>
    <div class="bg-panel flex rounded-full p-1">
      {#each ['light', 'dark'] as const as theme (theme)}
        <button
          class="rounded-full px-3 py-1 text-[13px] capitalize transition-colors {settings.theme ===
          theme
            ? 'bg-ink text-bg'
            : 'text-dim hover:text-ink'}"
          aria-pressed={settings.theme === theme}
          onclick={() => (settings.theme = theme)}>{theme}</button
        >
      {/each}
    </div>
  </div>

  <div class="flex items-center gap-2.5">
    <span class={label}>Accent</span>
    <div class="flex items-center gap-1.5">
      {#each ACCENTS as accent (accent.value)}
        <button
          class="size-6 rounded-full transition duration-200 hover:scale-125 {settings.accent ===
          accent.value
            ? 'ring-ink ring-offset-raised scale-110 ring-2 ring-offset-2'
            : ''}"
          style:background={accent.swatch}
          aria-label={accent.label}
          aria-pressed={settings.accent === accent.value}
          title={accent.label}
          onclick={() => (settings.accent = accent.value)}
        ></button>
      {/each}
    </div>
  </div>

  <label class="flex items-center gap-2.5">
    <span class={label}>Surface</span>
    <select
      bind:value={settings.tone}
      class="bg-panel text-ink rounded-full px-3 py-1.5 text-[13px] capitalize"
    >
      {#each TONES as tone (tone)}
        <option value={tone}>{tone}</option>
      {/each}
    </select>
  </label>

  <label class="flex min-w-[180px] flex-1 items-center gap-2.5">
    <span class={label}>Depth</span>
    <input type="range" min="0" max="100" bind:value={settings.depth} class="accent-pink w-full" />
    <span class="text-dim w-7 text-right font-mono text-[12px]">{settings.depth}</span>
  </label>

  <button
    class="text-dim hover:text-pink flex items-center gap-1.5 text-[13px] transition-colors"
    onclick={() => Object.assign(settings, DEFAULTS, { theme: settings.theme })}
  >
    <span class="icon-[lucide--rotate-ccw] size-3.5"></span>Reset
  </button>
</div>
