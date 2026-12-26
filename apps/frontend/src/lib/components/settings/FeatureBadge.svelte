<!-- @component App release maturity. Stable features need no label. -->
<script lang="ts">
  import maturity from '$lib/featureMaturity.json';
  import { m } from '$lib/i18n/messages';
  import { Pill } from '$lib/ui';

  let { feature }: { feature: keyof typeof maturity } = $props();
</script>

{#if maturity[feature] === 'experimental'}
  <Pill compact tone="action">{m('settings.maturity.experimental')}</Pill>
{:else if maturity[feature] === 'beta'}
  <Pill compact tone="action">{m('settings.maturity.beta')}</Pill>
{:else if maturity[feature] === 'deprecated'}
  <Pill compact tone="neutral">{m('settings.maturity.deprecated')}</Pill>
{/if}
