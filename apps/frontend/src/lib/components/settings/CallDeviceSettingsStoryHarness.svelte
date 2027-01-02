<script lang="ts">
  import type { MicrophoneMode } from '$lib/audio/microphoneCapture';
  import CallDeviceSettings from './CallDeviceSettings.svelte';
  import { CallPreferencesState } from '$lib/state/servers/callPreferences.svelte';
  function createPreferences(unavailable: boolean, threshold: number, mode: MicrophoneMode) {
    const preferences = new CallPreferencesState('storybook-call-devices');
    preferences.setDevice('audioinput', unavailable ? 'unavailable-microphone' : '');
    preferences.setDevice('audiooutput', '');
    preferences.setDevice('videoinput', '');
    preferences.setJoinMuted(unavailable);
    preferences.setMicrophoneMode(mode);
    preferences.setMicrophoneThreshold(threshold);
    return preferences;
  }
  let {
    unavailable = false,
    inCall = false,
    threshold = -60,
    mode = 'standard',
    gateUnavailable = false
  }: {
    mode?: MicrophoneMode;
    unavailable?: boolean;
    inCall?: boolean;
    threshold?: number;
    gateUnavailable?: boolean;
  } = $props();
  let lastSwitch = $state('');
</script>

{#key `${unavailable}:${threshold}:${mode}`}
  {@const preferences = createPreferences(unavailable, threshold, mode)}
  <CallDeviceSettings
    {preferences}
    {inCall}
    {gateUnavailable}
    callLevel={inCall ? 0.6 : 0}
    onDeviceChange={async (kind, id) => {
      preferences.setDevice(kind, id);
      lastSwitch = `${kind}: ${id || 'default'}`;
    }}
  />
  {#if inCall}<p data-testid="active-device-switch">{lastSwitch}</p>{/if}
{/key}
