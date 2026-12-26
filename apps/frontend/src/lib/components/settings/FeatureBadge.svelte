<!-- @component Only settings cards supply a local fallback and omit the stable label. -->
<script lang="ts">
  import type { ServerFeatureMaturity } from '@chatto/client/api/server';
  import localMaturity from '$lib/featureMaturity.json';
  import { m } from '$lib/i18n/messages';
  import { Pill } from '$lib/ui';

  let {
    feature,
    serverMaturity,
    showStable = false
  }: {
    feature?: keyof typeof localMaturity;
    serverMaturity?: ServerFeatureMaturity;
    showStable?: boolean;
  } = $props();
  const maturity = $derived(serverMaturity ?? (feature ? localMaturity[feature] : undefined));
</script>

{#if maturity === 'stable' && showStable}
  <Pill compact tone="success">{m('settings.maturity.stable')}</Pill>
{:else if maturity === 'experimental'}
  <Pill compact tone="action">{m('settings.maturity.experimental')}</Pill>
{:else if maturity === 'beta'}
  <Pill compact tone="action">{m('settings.maturity.beta')}</Pill>
{:else if maturity === 'deprecated'}
  <Pill compact tone="neutral">{m('settings.maturity.deprecated')}</Pill>
{/if}
