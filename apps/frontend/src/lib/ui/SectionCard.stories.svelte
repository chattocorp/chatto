<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import SectionCard from './SectionCard.svelte';

  const { Story } = defineMeta({
    title: 'UI/Section Card',
    tags: ['autodocs'],
    parameters: {
      docs: {
        description: {
          component:
            'A titled group of content in a pane or sidebar. The title aligns with the card text. The card has the quiet raised finish of the user card and follows the Depth preference.'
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

{#snippet profileSections()}
  <SectionCard title="About">
    <p>Runs this server. Ask me about anything — and if I don't know, I know who does.</p>
  </SectionCard>
  <SectionCard title="Details" bodyClass="flex flex-col gap-2">
    <div class="flex items-center gap-2">
      <span class="iconify icon-[uil--clock-three] text-muted" aria-hidden="true"></span>
      09:28 local time
    </div>
    <div class="flex items-center gap-2">
      <span class="iconify icon-[uil--calendar-alt] text-muted" aria-hidden="true"></span>
      Member since 30 Nov 2026
    </div>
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
        {@render profileSections()}
      </div>
    {/each}
  </div>
</Story>

<Story name="Without title" asChild>
  <div class="w-80 bg-background p-4">
    <SectionCard>
      <p>A card without a title keeps the same padding and finish.</p>
    </SectionCard>
  </div>
</Story>
