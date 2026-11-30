<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import SectionCard from './SectionCard.svelte';
  import SectionCardRow from './SectionCardRow.svelte';

  const { Story } = defineMeta({
    title: 'UI/Section Card',
    tags: ['autodocs'],
    parameters: {
      docs: {
        description: {
          component:
            'A titled group of content in a pane or sidebar, with a fixed icon column. Pass icon for one block of content, or use SectionCardRow for several rows. The card bevel follows the Depth preference, without a gradient.'
        }
      }
    }
  });

  const depthModes = [
    { label: 'Flat', strength: 0, width: 1 },
    { label: 'Kinda 3D', strength: 0.75, width: 1 },
    { label: 'Very 3D', strength: 1.75, width: 1.5 }
  ];
</script>

<!-- A suffix keeps each section landmark name unique when one story repeats the sections. -->
{#snippet profileSections(suffix = '')}
  <SectionCard title={`About${suffix}`} icon="icon-[uil--user]">
    <p>Runs this server. Ask me about anything — and if I don't know, I know who does.</p>
  </SectionCard>
  <SectionCard title={`Details${suffix}`}>
    <SectionCardRow icon="icon-[uil--clock-three]">09:28 local time</SectionCardRow>
    <SectionCardRow icon="icon-[uil--calendar-alt]">Member since 30 Nov 2026</SectionCardRow>
  </SectionCard>
{/snippet}

<Story name="Profile sections" asChild>
  <div class="flex w-80 flex-col gap-6 bg-background p-4">
    {@render profileSections()}
  </div>
</Story>

<Story name="Depth levels" asChild>
  <div class="flex flex-wrap gap-6 bg-background p-4">
    {#each depthModes as mode (mode.label)}
      <div
        class="flex w-72 flex-col gap-6"
        style:--depth-strength={mode.strength}
        style:--depth-width={mode.width}
      >
        <h2 class="font-semibold">{mode.label}</h2>
        {@render profileSections(` (${mode.label})`)}
      </div>
    {/each}
  </div>
</Story>

<Story name="Without title" asChild>
  <div class="w-80 bg-background p-4">
    <SectionCard icon="icon-[uil--info-circle]">
      <p>A card without a title keeps the same padding, icon column, and finish.</p>
    </SectionCard>
  </div>
</Story>
