<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import ChoiceGroup from './ChoiceGroup.svelte';

  const { Story } = defineMeta({
    title: 'UI/Forms/ChoiceGroup',
    component: ChoiceGroup,
    tags: ['autodocs'],
    parameters: {
      docs: {
        description: {
          component:
            'One-of-many settings choice with bordered rows, an outlined empty indicator, and a filled selected indicator.'
        }
      }
    }
  });
</script>

<script lang="ts">
  let selected = $state('system');
</script>

<Story name="Group" asChild>
  <div class="max-w-md">
    <ChoiceGroup
      label="Display theme"
      options={[
        { value: 'system', label: 'System', description: 'Follow this device.' },
        { value: 'light', label: 'Light', description: 'Always use the light theme.' },
        { value: 'dark', label: 'Dark', description: 'Always use the dark theme.' }
      ]}
      value={selected}
      onchange={(value) => (selected = value)}
    />
  </div>
</Story>

<Story name="Disabled" asChild>
  <div class="max-w-md">
    <ChoiceGroup
      label="Managed setting"
      options={[
        { value: 'automatic', label: 'Automatic', description: 'Managed by the server.' },
        { value: 'custom', label: 'Custom' }
      ]}
      value="automatic"
      disabled
      onchange={() => {}}
    />
  </div>
</Story>

<Story name="Wrapped help text" asChild>
  <div class="max-w-xs">
    <ChoiceGroup
      label="Registration mode"
      options={[
        {
          value: 'open',
          label: 'Open registration',
          description:
            'Anyone can create an account using the signup methods configured on this server.'
        },
        {
          value: 'invite_only',
          label: 'Invite code required',
          description:
            'New accounts need a single-use invitation code. Existing users can still sign in.'
        }
      ]}
      value="open"
      onchange={() => {}}
    />
  </div>
</Story>

<Story name="Required with error" asChild>
  <ChoiceGroup
    label="Shipping"
    required
    error="Choose a delivery method."
    options={[
      { value: 'post', label: 'Post' },
      { value: 'pickup', label: 'Pick up' }
    ]}
    value={null}
    onchange={() => {}}
  />
</Story>
