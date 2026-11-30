<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import InsetCard from './InsetCard.svelte';

  const { Story } = defineMeta({
    title: 'UI/Inset Card',
    tags: ['autodocs'],
    parameters: {
      docs: {
        description: {
          component:
            'A titled Inset Frame card for grouped content in panes and sidebars. The title sits on the raised rim and aligns with the body text. Lighting, border, and inset follow the Depth preference through inset-frame and inset-content.'
        }
      }
    }
  });
</script>

<Story name="Profile sections" asChild>
  <div class="flex w-80 flex-col gap-4 bg-background p-4">
    <InsetCard title="About">
      <p>Runs this server. Ask me about anything — and if I don't know, I know who does.</p>
    </InsetCard>
    <InsetCard title="Details" bodyClass="flex flex-col gap-2">
      <div class="flex items-center gap-2">
        <span class="iconify icon-[uil--clock-three] text-muted" aria-hidden="true"></span>
        09:28 local time
      </div>
      <div class="flex items-center gap-2">
        <span class="iconify icon-[uil--calendar-alt] text-muted" aria-hidden="true"></span>
        Member since 30 Nov 2026
      </div>
    </InsetCard>
  </div>
</Story>

<Story name="Without title" asChild>
  <div class="w-80 bg-background p-4">
    <InsetCard>
      <p>A card without a title keeps the same rim and body padding.</p>
    </InsetCard>
  </div>
</Story>
