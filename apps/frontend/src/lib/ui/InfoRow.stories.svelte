<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';

  import InfoRow from './InfoRow.svelte';
  import MenuItem from './MenuItem.svelte';

  const { Story } = defineMeta({
    title: 'UI/Lists and data/InfoRow',
    component: InfoRow,
    tags: ['autodocs'],
    parameters: {
      docs: {
        description: {
          component:
            'Static information rows with a muted icon or an emoji. They share the geometry of menu entries, so facts and commands align in one icon column. Group them in info-row-list, which sets the space below a divider; add gap-1 for commands.'
        }
      }
    }
  });
</script>

<script lang="ts">
  import { provideMenuContext } from './menuContext.svelte';

  provideMenuContext({ presentation: () => 'floating', containerRole: () => 'group' });
</script>

<Story name="Facts and commands" asChild>
  <div class="w-72 bg-background">
    <div class="info-row-list px-2 pb-1">
      <InfoRow>
        {#snippet leading()}🌴{/snippet}
        Vacation
      </InfoRow>
      <InfoRow icon="icon-[uil--tag-alt]">Owner, Admin, Moderator</InfoRow>
      <InfoRow icon="icon-[uil--clock-three]">
        A long value wraps below its first line and keeps the icon on that line.
      </InfoRow>
    </div>
    <div class="info-row-list gap-1 border-t border-border p-2">
      <MenuItem icon="icon-[uil--comment-alt-message]">Open conversation</MenuItem>
      <MenuItem icon="icon-[uil--copy]">Copy user ID</MenuItem>
    </div>
  </div>
</Story>
