<script lang="ts">
  // The parts that show depth most: raised controls and recessed indicators.
  import Checkbox from '$chatto/ui/form/Checkbox.svelte';
  import Select from '$chatto/ui/form/Select.svelte';
  import Button from '$chatto/ui/form/Button.svelte';
  import SegmentedControl from '$chatto/ui/SegmentedControl.svelte';

  let mode = $state('kinda');
  let on = $state(true);
  let off = $state(false);
</script>

<div class="flex flex-wrap items-end gap-x-8 gap-y-5">
  <div class="flex items-center gap-3">
    <Button>Raised</Button>
    <Button variant="neutral">Raised</Button>
    <Button variant="ghost">Flat</Button>
  </div>
  <SegmentedControl
    label="Depth mode"
    value={mode}
    onchange={(value) => (mode = value)}
    options={[
      { value: 'flat', label: 'Flat' },
      { value: 'kinda', label: 'Kinda 3D' },
      { value: 'very', label: 'Very 3D' }
    ]}
  />
  <div class="w-48">
    <Select
      id="demo-depth-select"
      label="A select field"
      labelHidden
      value="raised"
      options={[{ value: 'raised', label: 'A raised select' }]}
    />
  </div>
</div>
<div class="mt-5 grid max-w-xl gap-2 sm:grid-cols-2">
  <Checkbox id="demo-depth-on" bind:checked={on} label="A selected indicator" />
  <Checkbox id="demo-depth-off" bind:checked={off} label="An empty indicator" />
</div>
