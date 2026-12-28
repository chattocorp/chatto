<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import Checkbox from './Checkbox.svelte';
  import Select from './Select.svelte';
  import TextInput from './TextInput.svelte';

  const componentDescription = `
Use Checkbox for independent boolean settings. Prefer immediate-save behavior for settings where
one checkbox maps to one backend change, and keep supporting text inside the component instead of
building custom option rows. Its selected row matches ChoiceGroup, while the square check indicator
distinguishes a boolean setting from a one-of-many choice. Rows have a border,
an outlined empty indicator, and a filled checked indicator.
`.trim();

  const { Story } = defineMeta({
    title: 'UI/Forms/Checkbox',
    component: Checkbox,
    tags: ['autodocs'],
    parameters: {
      docs: {
        description: { component: componentDescription }
      }
    }
  });
</script>

<script lang="ts">
  let a = $state(false);
  let b = $state(true);
  let c = $state(false);
  let d = $state(false);
  let loadingValue = $state(true);
  let saved = $state(false);
  let saveError = $state('');
</script>

<Story name="Save before committing" asChild>
  <Checkbox
    id="async-save"
    label="Automatic updates"
    checked={saved}
    onCheckedChange={async (value) => {
      await new Promise((resolve) => setTimeout(resolve, 600));
      saved = value;
    }}
  />
</Story>

<Story name="Failed save keeps the committed value" asChild>
  <Checkbox
    id="failed-save"
    label="Automatic updates"
    checked
    error={saveError}
    onCheckedChange={async () => {
      await new Promise((resolve) => setTimeout(resolve, 600));
      saveError = 'Could not save. Try again.';
    }}
  />
</Story>

<Story
  name="Default"
  asChild
  parameters={{
    docs: {
      description: { story: 'Default boolean option with a visible label.' }
    }
  }}
>
  <Checkbox id="a" bind:checked={a} label="Send me email notifications" />
</Story>

<Story
  name="Pre-checked"
  asChild
  parameters={{
    docs: {
      description: {
        story: 'The complete checked row uses the same action treatment as a selected ChoiceGroup.'
      }
    }
  }}
>
  <Checkbox id="b" bind:checked={b} label="Public room (visible in listings)" />
</Story>

<Story
  name="Option with help text"
  asChild
  parameters={{
    docs: {
      description: {
        story:
          'Descriptions belong inside the checkbox component when they explain the specific option.'
      }
    }
  }}
>
  <Checkbox
    id="with-description"
    bind:checked={b}
    label="Universal room"
    description="Every member who can join this room is a member automatically."
  />
</Story>

<Story
  name="With error"
  asChild
  parameters={{
    docs: {
      description: { story: 'Errors are attached to the option they block.' }
    }
  }}
>
  <Checkbox
    id="c"
    bind:checked={c}
    label="I accept the terms"
    error="You must accept the terms to continue."
  />
</Story>

<Story name="List toolbar" asChild>
  <div class="list-toolbar">
    <TextInput
      label="Search features"
      labelHidden
      placeholder="Search features"
      leadingIcon="iconify icon-[uil--search]"
    />
    <div class="max-w-full min-w-0">
      <Select
        id="maturity"
        label="Maturity"
        labelHidden
        options={[
          { value: '', label: 'All maturity levels' },
          { value: 'stable', label: 'Stable' }
        ]}
      />
    </div>
    <div class="max-w-full min-w-0">
      <Checkbox id="client-only" label="Hide client-only features" />
    </div>
  </div>
</Story>

<Story name="Disabled" asChild>
  <Checkbox id="d" bind:checked={d} label="Disabled option" disabled />
</Story>

<Story name="Saving" asChild>
  <Checkbox
    id="loading"
    bind:checked={loadingValue}
    label="Community moderator"
    description="Role assignment is being updated."
    loading
  />
</Story>

<Story
  name="Group"
  asChild
  parameters={{
    docs: {
      description: {
        story: 'Use a simple vertical stack when several independent settings belong together.'
      }
    }
  }}
>
  <div class="flex flex-col gap-2">
    <Checkbox id="g1" bind:checked={a} label="Mentions" />
    <Checkbox id="g2" bind:checked={b} label="Direct messages" />
    <Checkbox id="g3" bind:checked={c} label="Replies in my threads" />
    <Checkbox id="g4" bind:checked={d} label="All messages in subscribed rooms" />
  </div>
</Story>

<Story name="Inside a scrolled pane" asChild>
  <div class="relative h-48 overflow-hidden">
    <div class="h-full overflow-auto">
      <div class="h-64" aria-hidden="true"></div>
      <Checkbox id="scrolled-story" label="Low-cut filter" />
    </div>
  </div>
</Story>

<Story name="Wrapped help text" asChild>
  <div class="flex max-w-xs flex-col gap-2">
    <Checkbox
      id="wrapped-checked"
      label="Email notifications"
      description="Send an email when someone mentions you while you are away from this server."
      checked
    />
    <Checkbox
      id="wrapped-unchecked"
      label="Show my time zone"
      description="Other members can see your current local time when they open your profile."
    />
  </div>
</Story>

<Story name="Required" asChild><Checkbox id="accept" label="I agree" required /></Story>
