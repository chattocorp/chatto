<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import EmojiAutocomplete from './EmojiAutocomplete.svelte';
  import icon from '../../../../static/icons/icon-192.png?inline';

  const { Story } = defineMeta({
    title: 'Features/Composer/EmojiAutocomplete',
    component: EmojiAutocomplete,
    tags: ['autodocs']
  });
</script>

<Story name="Server and built-in emoji" asChild>
  <div class="relative mt-64 w-80 max-w-full rounded-md border border-border bg-surface p-3">
    :cha
    <EmojiAutocomplete
      query="cha"
      results={[
        {
          name: 'ChattoMark',
          emoji: ':ChattoMark:',
          tags: [],
          custom: { id: 'example', imageUrl: icon }
        },
        { name: 'chair', emoji: '🪑', tags: [] },
        { name: 'champagne', emoji: '🍾', tags: [] }
      ]}
      onSelect={() => {}}
      onClose={() => {}}
    />
  </div>
</Story>
