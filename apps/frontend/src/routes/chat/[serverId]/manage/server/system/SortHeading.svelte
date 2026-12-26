<!-- @component Keyboard-operable column sort with its direction on the header. -->
<script lang="ts" generics="Key extends string">
  let {
    label,
    field,
    sort
  }: {
    label: string;
    field: Key;
    sort: { field: Key; descending: boolean; toggle: (field: Key) => void };
  } = $props();
  const active = $derived(sort.field === field);
</script>

<th
  class="table-header-cell"
  aria-sort={active ? (sort.descending ? 'descending' : 'ascending') : undefined}
>
  <button
    type="button"
    class="inline-flex cursor-pointer items-center gap-1 hover:text-action"
    onclick={() => sort.toggle(field)}
  >
    {label}<span
      aria-hidden="true"
      class={[
        'iconify shrink-0',
        active ? 'text-action' : 'text-muted',
        active
          ? sort.descending
            ? 'icon-[uil--arrow-down]'
            : 'icon-[uil--arrow-up]'
          : 'icon-[uil--sort]'
      ]}
    ></span>
  </button>
</th>
