<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import { spyOn, within } from 'storybook/test';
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

<Story
  name="Local camera preview"
  beforeEach={() => {
    const capture = spyOn(navigator.mediaDevices, 'getUserMedia').mockImplementation(async () => {
      const canvas = document.createElement('canvas');
      canvas.width = 1280;
      canvas.height = 720;
      const context = canvas.getContext('2d')!;
      context.fillStyle = '#253b56';
      context.fillRect(0, 0, 1280, 720);
      context.fillStyle = '#efbc68';
      context.beginPath();
      context.arc(350, 270, 120, 0, 2 * Math.PI);
      context.fill();
      context.fillStyle = '#517682';
      context.beginPath();
      context.moveTo(0, 720);
      context.lineTo(800, 280);
      context.lineTo(1280, 590);
      context.lineTo(1280, 720);
      context.fill();
      return canvas.captureStream(30);
    });
    return () => capture.mockRestore();
  }}
  play={async ({ canvasElement, userEvent }) => {
    await userEvent.click(within(canvasElement).getByRole('button', { name: 'Preview camera' }));
  }}
  asChild
>
  <CallDeviceSettingsStoryHarness inCall />
</Story>
