<!-- @component Search the selected server's published products and their capabilities. -->
<script lang="ts">
  import type { PublicServerFeature } from '@chatto/client/api/server';
  import { m } from '$lib/i18n/messages';
  import { getReactiveLocale } from '$lib/i18n/state.svelte';
  import { Panel, Pill } from '$lib/ui';
  import { Checkbox, Select, TextInput } from '$lib/ui/form';
  import FeatureBadge from '../settings/FeatureBadge.svelte';

  let { entries }: { entries: readonly PublicServerFeature[] } = $props();
  const id = $props.id();
  let search = $state('');
  let maturity = $state('all');
  let hideClientOnly = $state(false);
  const maturityOptions = $derived([
    { value: 'all', label: m('chat.server_info.all_maturities') },
    { value: 'stable', label: m('settings.maturity.stable') },
    { value: 'beta', label: m('settings.maturity.beta') },
    { value: 'experimental', label: m('settings.maturity.experimental') },
    { value: 'deprecated', label: m('settings.maturity.deprecated') }
  ]);
  const locale = $derived(getReactiveLocale());
  const groups = $derived.by(() => {
    // A capability can precede its product. Keep older entries without a parent visible.
    const byId = new Map(
      entries.filter((entry) => entry.id && entry.name).map((entry) => [entry.id, entry])
    );
    const rows = [...byId.values()];
    const products = new Map(
      rows
        .filter(
          (entry) => !entry.productId || entry.productId === entry.id || !byId.has(entry.productId)
        )
        .map((product) => [product.id, { product, children: [] as PublicServerFeature[] }])
    );
    for (const entry of rows) {
      if (entry.productId && entry.productId !== entry.id) {
        products.get(entry.productId)?.children.push(entry);
      }
    }
    const collator = new Intl.Collator(locale);
    return [...products.values()].sort((a, b) => collator.compare(a.product.name, b.product.name));
  });
  const results = $derived.by(() => {
    const term = search.trim().toLocaleLowerCase(locale);
    const matches = (entry: PublicServerFeature) =>
      [entry.name, entry.description].some((text) => text.toLocaleLowerCase(locale).includes(term));
    return groups.filter(({ product, children }) => {
      if (hideClientOnly && product.clientOnly) return false;
      if (maturity !== 'all' && product.maturity !== maturity) return false;
      return !term || matches(product) || children.some(matches);
    });
  });
</script>

{#snippet introduced(version: string)}
  {#if version.trim()}
    <span class="ms-auto min-w-0 text-xs text-muted">
      {m('chat.server_info.since_version', { version })}
    </span>
  {/if}
{/snippet}

<Panel title={m('chat.server_info.features')} count={results.length}>
  <div class="list-toolbar">
    <TextInput
      label={m('chat.server_info.search_features')}
      labelHidden
      placeholder={m('chat.server_info.search_features')}
      leadingIcon="iconify icon-[uil--search]"
      bind:value={search}
    />
    <div class="max-w-full min-w-0">
      <Select
        id={id + '-maturity'}
        label={m('chat.server_info.maturity')}
        labelHidden
        options={maturityOptions}
        bind:value={maturity}
      />
    </div>
    <div class="max-w-full min-w-0">
      <Checkbox
        id={id + '-client-only'}
        label={m('chat.server_info.hide_client_only')}
        bind:checked={hideClientOnly}
      />
    </div>
  </div>
  <p role="status" class="mt-4 text-muted empty:mt-0">
    {results.length ? '' : m('quick_switcher.no_results')}
  </p>
  {#if results.length}
    <ul class="mt-4 divide-y divide-border">
      {#each results as { product, children } (product.id)}
        <li class="py-4 break-words first:pt-0 last:pb-0">
          <div class="flex flex-wrap items-center gap-2">
            <h3 class="min-w-0 font-medium text-text" dir="auto">{product.name}</h3>
            <FeatureBadge serverMaturity={product.maturity} showStable />
            {#if product.clientOnly}
              <Pill compact tone="neutral">{m('chat.server_info.client_only')}</Pill>
            {/if}
            {@render introduced(product.introducedVersion)}
          </div>
          <p class="mt-1 text-sm text-muted" dir="auto">{product.description}</p>
          {#if children.length}
            <ul class="mt-3 space-y-3 border-s-2 border-border ps-4 text-sm">
              {#each children as child (child.id)}
                <li>
                  <div class="flex flex-wrap items-center gap-x-2 gap-y-1">
                    <h4 class="min-w-0 font-medium text-text" dir="auto">{child.name}</h4>
                    {@render introduced(child.introducedVersion)}
                  </div>
                  <p class="text-muted" dir="auto">{child.description}</p>
                </li>
              {/each}
            </ul>
          {/if}
        </li>
      {/each}
    </ul>
  {/if}
</Panel>
