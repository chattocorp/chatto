<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import DetailItem from './DetailItem.svelte';
  import DetailList from './DetailList.svelte';

  const { Story } = defineMeta({
    title: 'UI/Lists and data/DetailItem',
    component: DetailItem,
    parameters: {
      docs: {
        description: {
          component:
            'One label and value in a DetailList. Long values wrap unless the value truncates itself.'
        }
      }
    }
  });
</script>

<Story name="Values" asChild>
  <div class="max-w-sm">
    <DetailList>
      <DetailItem label="Text">No self-rename recorded.</DetailItem>
      <DetailItem label="Technical" mono
        >evt.user.UGN4yZ30ZtWqbvF.privileged_mode_activated</DetailItem
      >
      <DetailItem label="Truncated" mono>
        <span class="block truncate" title="ND6PVOGE6VPTFIMKSK7ZEXAMPLEEXAMPLEEXAMPLE">
          ND6PVOGE6VPTFIMKSK7ZEXAMPLEEXAMPLEEXAMPLE
        </span>
      </DetailItem>
    </DetailList>
  </div>
</Story>
