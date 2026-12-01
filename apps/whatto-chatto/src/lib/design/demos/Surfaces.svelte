<script lang="ts">
  // The four surface levels, each one level above the surface that contains it.
  const label = 'font-mono text-sm text-muted';
</script>

<div class="rounded-xl border border-border bg-background p-4">
  <p class={label}>background</p>
  <div class="mt-3 rounded-lg bg-surface p-4">
    <p class={label}>surface</p>
    <div class="mt-3 rounded-md bg-surface-emphasized p-4">
      <p class={label}>surface-emphasized</p>
      <div class="mt-3 rounded-md bg-surface-strong p-4">
        <p class={label}>surface-strong</p>
      </div>
    </div>
  </div>
</div>
