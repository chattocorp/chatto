<script lang="ts">
  // The variants and the sizes of Button, and its loading and disabled states.
  import Button from '$chatto/ui/form/Button.svelte';

  let saving = $state(false);

  function save() {
    saving = true;
    setTimeout(() => (saving = false), 1600);
  }
</script>

<div class="flex flex-wrap items-center gap-3">
  <Button loading={saving} loadingText="Saving" onclick={save}>Save changes</Button>
  <Button variant="neutral">Open room</Button>
  <Button variant="secondary">Cancel</Button>
  <Button variant="ghost">Skip</Button>
</div>

<div class="mt-4 flex flex-wrap items-center gap-3">
  <Button variant="warning">Archive room</Button>
  <Button variant="danger">Delete room</Button>
  <Button variant="danger-secondary">Remove member</Button>
  <Button variant="danger-ghost">Joined</Button>
</div>

<div class="mt-4 flex flex-wrap items-center gap-3">
  <Button size="lg">Large</Button>
  <Button size="md">Medium</Button>
  <Button size="sm">Small</Button>
  <Button size="xs">Extra small</Button>
  <Button size="icon" label="Add a room">
    <span class="iconify icon-[uil--plus]"></span>
  </Button>
  <Button disabled>Disabled</Button>
</div>
