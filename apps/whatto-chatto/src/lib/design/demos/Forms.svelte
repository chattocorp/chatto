<script lang="ts">
  // The form fields: text, a compact choice, a boolean, and one of many.
  import Checkbox from '$chatto/ui/form/Checkbox.svelte';
  import Select from '$chatto/ui/form/Select.svelte';
  import TextInput from '$chatto/ui/form/TextInput.svelte';
  import ChoiceRow from '$chatto/ui/ChoiceRow.svelte';
  import SegmentedControl from '$chatto/ui/SegmentedControl.svelte';

  let name = $state('release-planning');
  let handle = $state('Release Planning');
  let retention = $state('forever');
  let notify = $state(true);
  let theme = $state('system');
  let density = $state('comfortable');

  const error = $derived(
    /^[a-z0-9-]*$/.test(handle) ? undefined : 'Use lower case letters, digits, and hyphens.'
  );
</script>

<div class="grid gap-x-8 gap-y-6 md:grid-cols-2">
  <div class="flex flex-col gap-5">
    <TextInput
      label="Room name"
      bind:value={name}
      required
      description="Members see this name in the room list."
    />
    <TextInput label="Room address" bind:value={handle} {error} />
    <Select
      id="demo-retention"
      label="Keep messages"
      bind:value={retention}
      options={[
        { value: 'forever', label: 'Forever' },
        { value: 'year', label: 'For one year' },
        { value: 'month', label: 'For 30 days' }
      ]}
    />
    <Checkbox
      id="demo-notify"
      bind:checked={notify}
      label="Notify me about replies"
      description="Applies to this room only."
    />
  </div>

  <div class="flex flex-col gap-5">
    <div class="flex flex-col gap-2" role="radiogroup" aria-label="Display theme">
      <ChoiceRow
        label="System"
        description="Follow this device."
        selected={theme === 'system'}
        onclick={() => (theme = 'system')}
      />
      <ChoiceRow label="Light" selected={theme === 'light'} onclick={() => (theme = 'light')} />
      <ChoiceRow label="Dark" selected={theme === 'dark'} onclick={() => (theme = 'dark')} />
    </div>
    <SegmentedControl
      label="Density"
      value={density}
      onchange={(value) => (density = value)}
      options={[
        { value: 'compact', label: 'Compact' },
        { value: 'comfortable', label: 'Comfortable' },
        { value: 'spacious', label: 'Spacious' }
      ]}
    />
  </div>
</div>
