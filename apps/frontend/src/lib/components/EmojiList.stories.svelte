<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import {
    CustomEmoji,
    CustomEmojiSelectionAvailability,
    CustomEmojiDeleteAvailability,
    CustomEmojiReplaceImageAvailability
  } from '@chatto/api-types/api/v1/custom_emojis_pb';
  import icon from '../../../static/icons/icon-192.png?inline';
  import EmojiList from './EmojiList.svelte';
  const { Story } = defineMeta({
    title: 'Features/Servers/EmojiList',
    component: EmojiList,
    tags: ['autodocs']
  });
  const entries = [
    new CustomEmoji({
      id: 'a',
      creatorId: 'a',
      display: { name: 'ChattoMark' },
      deleteAvailability: CustomEmojiDeleteAvailability.ALLOWED,
      replaceImageAvailability: CustomEmojiReplaceImageAvailability.ALLOWED
    }),
    new CustomEmoji({ id: 'b', display: { name: 'AQuiteLongNameForANarrowScreenToDisplay' } }),
    new CustomEmoji({
      id: 'c',
      creatorId: 'c',
      display: { name: 'Heart' },
      selectionAvailability: CustomEmojiSelectionAvailability.BUILTIN_CONFLICT,
      deleteAvailability: CustomEmojiDeleteAvailability.ALLOWED
    })
  ];
</script>

{#snippet list(rows: CustomEmoji[])}
  <EmojiList
    {rows}
    creator={(id) => (id === 'a' ? 'Dana' : 'Alex')}
    thumbnail={(row) => ({ id: row.id, imageUrl: icon })}
    onreplace={() => {}}
    ondelete={() => {}}
  />
{/snippet}
<Story name="Server emoji" asChild>{@render list(entries)}</Story>
<Story name="Empty" asChild>{@render list([])}</Story>
