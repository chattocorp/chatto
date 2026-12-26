<!-- @component Choose a sort field and reverse the card order. -->
<script lang="ts" generics="Key extends string">
  import { m } from '$lib/i18n/messages';
  import { IconButton } from '$lib/ui';
  import { Select } from '$lib/ui/form';
  import type { CardSort } from './cardSort.svelte';
  let {
    label,
    options,
    sort
  }: { label: string; options: { value: Key; label: string }[]; sort: CardSort<Key> } = $props();
  const id = $props.id();
  function change(field: string) {
    const option = options.find((item) => item.value === field);
    if (option && option.value !== sort.field) sort.toggle(option.value);
  }
</script>

<div class="mb-4 flex flex-wrap items-center gap-2">
  <span aria-hidden="true" class="text-sm text-muted">{m('admin.system.sort_by')}</span>
  <Select
    {id}
    label={m('admin.system.sort_by') + ' · ' + label}
    labelHidden
    {options}
    value={sort.field}
    onValueChange={change}
  />
  <IconButton
    label={label +
      ' · ' +
      (sort.descending ? m('admin.system.descending') : m('admin.system.ascending'))}
    icon={sort.descending ? 'icon-[uil--arrow-down]' : 'icon-[uil--arrow-up]'}
    onclick={() => sort.toggle(sort.field)}
  />
</div>
