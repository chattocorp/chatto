<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import SectionCard from './SectionCard.svelte';
  import SectionCardRow from './SectionCardRow.svelte';

  const { Story } = defineMeta({
    title: 'UI/Section Card Row',
    tags: ['autodocs'],
    parameters: {
      docs: {
        description: {
          component:
            'One row of a Section Card. All rows share the card icon column, so icons and text align, including rows with several lines.'
        }
      }
    }
  });
</script>

<Story name="Rows" asChild>
  <div class="w-80 bg-background p-4">
    <SectionCard title="Details">
      <SectionCardRow icon="icon-[uil--clock-three]">
        <div>09:28 local time</div>
        <div class="text-muted">Europe/Berlin · Same time as you</div>
      </SectionCardRow>
      <SectionCardRow icon="icon-[uil--calendar-alt]">Member since 30 Nov 2026</SectionCardRow>
    </SectionCard>
  </div>
</Story>

<Story name="Grouped list" asChild>
  <div class="w-80 bg-background p-4">
    <SectionCard title="What it can do">
      <SectionCardRow icon="icon-[uil--users-alt]">
        <h4 class="font-medium">Rooms it has joined</h4>
      </SectionCardRow>
      <SectionCardRow icon="icon-[uil--check]" class="text-muted">
        Read threads it authored or where it was directly mentioned
      </SectionCardRow>
      <SectionCardRow icon="icon-[uil--check]" class="text-muted">
        Attach files to messages
      </SectionCardRow>
    </SectionCard>
  </div>
</Story>
