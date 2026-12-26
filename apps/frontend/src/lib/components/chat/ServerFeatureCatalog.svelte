<!-- @component Search the selected server's published products and their capabilities. -->
<script module lang="ts">
  import categories from '$lib/featureCategories.json';
  const categoryByProduct = new Map(Object.entries(categories));
</script>

<script lang="ts">
  import type { PublicServerFeature } from '@chatto/client/api/server';
  import { m } from '$lib/i18n/messages';
  import { getReactiveLocale } from '$lib/i18n/state.svelte';
  import { Panel, Pill } from '$lib/ui';
  import { Checkbox, Select, TextInput } from '$lib/ui/form';
  import { featureArtwork } from './featureArtwork';

  let { entries }: { entries: readonly PublicServerFeature[] } = $props();
  const id = $props.id();
  let search = $state('');
  let category = $state('all');
  const categoryOptions = $derived([
    { value: 'all', label: m('chat.server_info.all_categories') },
    { value: 'Accounts', label: m('chat.server_info.categories.accounts') },
    { value: 'Administration', label: m('chat.server_info.categories.administration') },
    { value: 'Apps', label: m('chat.server_info.categories.apps') },
    { value: 'Integrations', label: m('chat.server_info.categories.integrations') },
    { value: 'Messaging', label: m('chat.server_info.categories.messaging') },
    { value: 'Notifications', label: m('chat.server_info.categories.notifications') }
  ]);
  let maturity = $state('all');
  let hideClientOnly = $state(false);
  const actionTone = {
    idle: 'pill-tint pill-action hover:bg-action/20',
    selected: 'bg-action text-on-action hover:bg-action/90'
  };
  const maturityOptions = $derived([
    { value: 'all', label: m('chat.server_info.all_maturities') },
    {
      value: 'stable',
      label: m('settings.maturity.stable'),
      tone: {
        idle: 'pill-tint text-success hover:bg-success/20',
        selected: 'bg-success text-on-success hover:bg-success/90'
      }
    },
    { value: 'beta', label: m('settings.maturity.beta'), tone: actionTone },
    { value: 'experimental', label: m('settings.maturity.experimental'), tone: actionTone },
    {
      value: 'deprecated',
      label: m('settings.maturity.deprecated'),
      tone: {
        idle: 'pill-neutral hover:bg-surface-strong',
        selected: 'bg-neutral-action text-on-neutral-action hover:bg-neutral-action-hover'
      }
    }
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
        .map((product) => {
          const key = categoryByProduct.get(product.productId ?? product.id);
          const productCategory = categoryOptions.find((option) => option.value === key);
          return [product.id, { product, productCategory, children: [] as PublicServerFeature[] }];
        })
    );
    for (const entry of rows) {
      if (entry.productId && entry.productId !== entry.id) {
        products.get(entry.productId)?.children.push(entry);
      }
    }
    const collator = new Intl.Collator(locale);
    return [...products.values()].sort((a, b) => collator.compare(a.product.name, b.product.name));
  });
  // Small grid rows let the next card start in the shortest column while
  // preserving alphabetical DOM order. Start alignment keeps each measurement
  // independent of the span, including when a disclosure opens or text wraps.
  const rowHeight = 4;
  const cardGap = 16;
  let sizes: ResizeObserver | undefined;
  function sizeCard(card: HTMLLIElement) {
    sizes ??= new ResizeObserver((entries) => {
      // Updating spans resizes the enclosing pane. Let its observers finish first.
      requestAnimationFrame(() => {
        for (const { target, borderBoxSize } of entries) {
          if (!(target instanceof HTMLLIElement) || !target.isConnected) continue;
          const rows = Math.ceil((borderBoxSize[0].blockSize + cardGap) / rowHeight);
          target.style.gridRowEnd = 'span ' + rows;
        }
      });
    });
    const observer = sizes;
    observer.observe(card, { box: 'border-box' });
    return () => observer.unobserve(card);
  }

  async function toggleFilter(
    filter: 'category' | 'maturity',
    value: string,
    button: HTMLButtonElement
  ) {
    if (filter === 'category') category = category === value ? 'all' : value;
    else maturity = maturity === value ? 'all' : value;

    // The observer measures restored cards in frame one and writes spans in
    // frame two. Scroll in frame three, once the new grid positions are final.
    for (let frame = 0; frame < 3; frame++) {
      await new Promise((resolve) => requestAnimationFrame(resolve));
    }
    if (button.matches(':focus')) button.scrollIntoView({ block: 'nearest' });
  }

  const term = $derived(search.trim().toLocaleLowerCase(locale));
  function matches(entry: PublicServerFeature) {
    return [entry.name, entry.description].some((text) =>
      text.toLocaleLowerCase(locale).includes(term)
    );
  }
  const results = $derived(
    groups.filter(({ product, productCategory, children }) => {
      if (category !== 'all' && productCategory?.value !== category) return false;
      if (hideClientOnly && product.clientOnly) return false;
      if (maturity !== 'all' && product.maturity !== maturity) return false;
      return !term || matches(product) || children.some(matches);
    })
  );
</script>

{#snippet introduced(version: string)}
  {#if version.trim()}
    <span class="min-w-0 text-xs text-muted">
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
        id={id + '-category'}
        label={m('chat.server_info.category')}
        labelHidden
        options={categoryOptions}
        bind:value={category}
      />
    </div>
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
    <ul
      class="mt-5 grid grid-cols-[repeat(auto-fill,minmax(min(100%,16rem),1fr))] items-start"
      style:grid-auto-rows={`minmax(${rowHeight}px, auto)`}
      style:column-gap={cardGap + 'px'}
    >
      {#each results as { product, productCategory, children } (product.id)}
        {@const artwork = featureArtwork(product.id)}
        {@const level = maturityOptions.find((option) => option.value === product.maturity)}
        <li
          {@attach sizeCard}
          class="flex min-w-0 flex-col rounded-xl border border-border bg-background p-4 break-words"
        >
          <div class="mb-3 flex items-center justify-between gap-2">
            <span class={['grid size-10 shrink-0 place-items-center rounded-lg', artwork.tint]}>
              <span aria-hidden="true" class={['iconify size-6', artwork.icon]}></span>
            </span>
            {#if level?.tone}
              {@const selected = maturity === level.value}
              <button
                type="button"
                class={[
                  'btn btn-compact scroll-my-16 gap-1',
                  selected ? level.tone.selected : level.tone.idle
                ]}
                aria-pressed={selected}
                onclick={(event) => toggleFilter('maturity', level.value, event.currentTarget)}
              >
                {#if selected}
                  <span class="iconify icon-[uil--check] size-4" aria-hidden="true"></span>
                {/if}
                {level.label}
              </button>
            {/if}
          </div>
          {#if productCategory}
            <button
              type="button"
              class="min-h-6 cursor-pointer scroll-my-16 self-start rounded text-start text-xs font-medium link aria-pressed:font-bold"
              aria-pressed={category === productCategory.value}
              onclick={(event) =>
                toggleFilter('category', productCategory.value, event.currentTarget)}
            >
              {productCategory.label}
            </button>
          {/if}
          <h3 class="text-base font-semibold text-text" dir="auto">{product.name}</h3>
          <p class="mt-1 text-sm text-muted" dir="auto">{product.description}</p>
          {#if children.length || product.clientOnly || product.introducedVersion.trim()}
            <div class="flex flex-wrap items-center gap-2 pt-4">
              {#if product.clientOnly}
                <Pill compact tone="neutral">{m('chat.server_info.client_only')}</Pill>
              {/if}
              {@render introduced(product.introducedVersion)}
              {#if children.length}
                {#key term}
                  <details class="group w-full" open={!!term && children.some(matches)}>
                    <summary
                      class="flex cursor-pointer list-none items-center gap-1 rounded text-sm font-medium text-link hover:text-link-hover [&::-webkit-details-marker]:hidden"
                    >
                      <span
                        class="iconify icon-[uil--angle-down] size-5 shrink-0 group-open:rotate-180"
                        aria-hidden="true"
                      ></span>
                      <span
                        >{m('chat.server_info.capabilities_count', {
                          count: children.length
                        })}</span
                      >
                      <span class="sr-only" dir="auto">{product.name}</span>
                    </summary>
                    <ul class="mt-3 space-y-3 text-sm">
                      {#each children as child (child.id)}
                        <li class="border-t border-border pt-3">
                          <h4 class="font-medium text-text" dir="auto">{child.name}</h4>
                          <p class="mt-1 text-muted" dir="auto">{child.description}</p>
                          {@render introduced(child.introducedVersion)}
                        </li>
                      {/each}
                    </ul>
                  </details>
                {/key}
              {/if}
            </div>
          {/if}
        </li>
      {/each}
    </ul>
  {/if}
</Panel>
