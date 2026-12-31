<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import { spyOn } from 'storybook/test';
  import CallDeviceSettings from './CallDeviceSettings.svelte';
  import CallDeviceSettingsStoryHarness from './CallDeviceSettingsStoryHarness.svelte';
  const { Story } = defineMeta({
    title: 'Features/Settings/CallDeviceSettings',
    component: CallDeviceSettings,
    tags: ['autodocs']
  });
</script>

<Story name="Default devices" asChild>
  <CallDeviceSettingsStoryHarness />
</Story>
<Story
  name="Many devices and long labels"
  beforeEach={() => {
    const devices = (['audioinput', 'audiooutput', 'videoinput'] as const).flatMap((kind) =>
      Array.from({ length: 20 }, (_, index) => ({
        kind,
        deviceId: `${kind}-${index}`,
        groupId: 'storybook',
        label: `Studio ${kind} ${index + 1} — Virtual conference and recording device with a long name`,
        toJSON() {
          return {};
        }
      }))
    );
    const enumerate = spyOn(navigator.mediaDevices, 'enumerateDevices').mockResolvedValue(devices);
    return () => enumerate.mockRestore();
  }}
  asChild
>
  <CallDeviceSettingsStoryHarness inCall />
</Story>
<Story name="Saved device unavailable" asChild>
  <CallDeviceSettingsStoryHarness unavailable />
</Story>
<Story name="During a call" asChild>
  <CallDeviceSettingsStoryHarness inCall />
</Story>

<Story name="Sensitivity during a call" asChild>
  <CallDeviceSettingsStoryHarness inCall mode="boost" threshold={-30} />
</Story>
<Story name="Sensitivity unavailable" asChild>
  <CallDeviceSettingsStoryHarness inCall mode="boost" threshold={-30} gateUnavailable />
</Story>

<Story name="Noise gate without voice boosting" asChild>
  <CallDeviceSettingsStoryHarness inCall threshold={-35} />
</Story>

<Story name="Unprocessed microphone" asChild>
  <CallDeviceSettingsStoryHarness inCall mode="unprocessed" threshold={-30} />
</Story>
