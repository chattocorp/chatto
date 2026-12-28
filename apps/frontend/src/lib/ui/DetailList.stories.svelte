<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import CopyId from './CopyId.svelte';
  import DetailItem from './DetailItem.svelte';
  import DetailList from './DetailList.svelte';
  import Panel from './Panel.svelte';
  import Pill from './Pill.svelte';

  const { Story } = defineMeta({
    title: 'UI/Lists and data/DetailList',
    component: DetailList,
    parameters: {
      docs: {
        description: {
          component:
            'Use DetailList for read-only labels and values. Choose rows for a record that the user reads from top to bottom, and stacked for an overview of short facts.'
        }
      }
    }
  });
</script>

<Story name="Rows" asChild>
  <Panel topEdge="text" bottomEdge="text" title="Details">
    <DetailList>
      <DetailItem label="Status"><Pill tone="success">Succeeded</Pill></DetailItem>
      <DetailItem label="ID" mono>
        d8391bdd190e7d3747baabdcad1d4a1ba2d2b360a3fb26aed38b3d1135458561
      </DetailItem>
      <DetailItem label="Attempts">1</DetailItem>
      <DetailItem label="Created">December 21, 2026 at 10:27 PM</DetailItem>
    </DetailList>
  </Panel>
</Story>

<Story name="Stacked" asChild>
  <Panel topEdge="text" title="User details">
    <DetailList layout="stacked">
      <DetailItem label="User ID"><CopyId value="UGN4yZ30ZtWqbvF" /></DetailItem>
      <DetailItem label="Joined">December 21, 2026</DetailItem>
      <DetailItem label="Email address">alice@example.com</DetailItem>
      <DetailItem label="Username changes">No self-rename recorded.</DetailItem>
      <DetailItem label="Roles" class="sm:col-span-2">
        <span class="flex flex-wrap gap-1"><Pill>Owner</Pill><Pill>Member</Pill></span>
      </DetailItem>
    </DetailList>
  </Panel>
</Story>
