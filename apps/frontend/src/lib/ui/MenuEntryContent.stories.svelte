<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';

  import MenuEntryContent from './MenuEntryContent.svelte';

  const { Story } = defineMeta({
    title: 'UI/MenuEntryContent',
    component: MenuEntryContent,
    tags: ['autodocs'],
    parameters: {
      docs: {
        description: {
          component:
            'The inside of a menu entry: a leading icon or custom leading content, the label, and optional trailing content. MenuItem uses it for commands; static rows, such as profile facts, use it inside menu-entry-layout so that they align with commands.'
        }
      }
    }
  });
</script>

<Story name="Static rows" asChild>
  <div class="w-72 rounded-md bg-background p-1">
    <div class="menu-entry-layout">
      <MenuEntryContent>
        {#snippet leading()}🌴{/snippet}
        Vacation
      </MenuEntryContent>
    </div>
    <div class="menu-entry-layout">
      <MenuEntryContent icon="icon-[uil--tag-alt] text-muted"
        >Owner, Admin, Moderator</MenuEntryContent
      >
    </div>
    <div class="menu-entry-layout">
      <MenuEntryContent icon="icon-[uil--clock-three] text-muted">
        A long value wraps below its own first line and keeps the icon on that line.
      </MenuEntryContent>
    </div>
  </div>
</Story>
