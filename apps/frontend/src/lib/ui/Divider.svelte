<!--
  @component
  A horizontal rule between blocks of content, with an optional centred label.

  `spacing="none"` removes the vertical margin, for lists whose items set
  their own padding, such as forum posts.
-->
<script lang="ts">
  let {
    label = '',
    spacing = 'default'
  }: {
    label?: string;
    /** `default` adds 24px above and below. `none` adds no margin. */
    spacing?: 'default' | 'none';
  } = $props();
</script>

{#if label}
  <div class={['flex items-center gap-3 text-sm text-muted', spacing === 'default' && 'my-6']}>
    <div class="h-px flex-1 bg-border"></div>
    {label}
    <div class="h-px flex-1 bg-border"></div>
  </div>
{:else}
  <div class={['h-px bg-border', spacing === 'default' && 'my-6']} role="separator"></div>
{/if}
