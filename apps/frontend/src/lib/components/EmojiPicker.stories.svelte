<script module lang="ts">
  import { defineMeta } from '@storybook/sveltekit';
  import EmojiPicker from './EmojiPicker.svelte';
  const { Story } = defineMeta({
    title: 'Features/Messages/EmojiPicker',
    component: EmojiPicker,
    args: { serverId: 'storybook', onSelect: () => {}, onClose: () => {} }
  });
</script>

<Story name="Composer" />
<Story name="Reaction sheet" asChild>
  <div data-menu-presentation="sheet" class="w-80 max-w-full">
    <EmojiPicker mode="reaction" serverId="storybook" onSelect={() => {}} onClose={() => {}} />
  </div>
</Story>
