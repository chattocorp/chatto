<!-- @component Select a card sort field or reverse its direction. -->
<script lang="ts" generics="Key extends string">
  import { m } from '$lib/i18n/messages';
  const id = $props.id();
  import type { CardSort } from './cardSort.svelte';
  let { label, field, sort }: { label: string; field: Key; sort: CardSort<Key> } = $props();
  const active = $derived(sort.field === field);
</script>

<button
  type="button"
  aria-pressed={active}
  aria-describedby={active ? id : undefined}
  class={[
    'inline-flex cursor-pointer items-center gap-1 rounded-lg px-2.5 py-2 text-sm font-medium',
    active ? 'bg-action/10 text-action' : 'text-muted hover:bg-surface-emphasized'
  ]}
  onclick={() => sort.toggle(field)}
>
  {label}
  {#if active}<span
      aria-hidden="true"
      class={['iconify', sort.descending ? 'icon-[uil--arrow-down]' : 'icon-[uil--arrow-up]']}
    ></span>{/if}
</button>
{#if active}<span {id} hidden
    >{sort.descending ? m('admin.system.descending') : m('admin.system.ascending')}</span
  >{/if}
