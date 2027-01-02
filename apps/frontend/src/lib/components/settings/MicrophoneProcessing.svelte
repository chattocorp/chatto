<!-- @component Local microphone effects; changes apply to the active call or voice test. -->
<script lang="ts">
  import { m } from '$lib/i18n/messages';
  import type { MicrophoneMode } from '$lib/audio/microphoneCapture';
  import { ChoiceGroup } from '$lib/ui';
  import type { CallPreferencesState } from '$lib/state/servers/callPreferences.svelte';
  import MicrophoneSensitivity from './MicrophoneSensitivity.svelte';

  let {
    preferences,
    level = 0,
    unavailable = false,
    onModeChange,
    onThresholdChange
  }: {
    preferences: CallPreferencesState;
    level?: number;
    unavailable?: boolean;
    onModeChange: (mode: MicrophoneMode) => Promise<void>;
    onThresholdChange?: (value: number) => Promise<void>;
  } = $props();

  const options = $derived([
    {
      value: 'unprocessed',
      label: m('voice.preferences.unprocessed'),
      description: m('voice.preferences.unprocessed_description')
    },
    {
      value: 'standard',
      label: m('voice.preferences.standard'),
      description: m('voice.preferences.standard_description')
    },
    ...(!unavailable || preferences.voiceBoosting
      ? [
          {
            value: 'boost' as const,
            label: m('voice.preferences.voice_boosting'),
            description: m('voice.preferences.voice_boosting_description')
          }
        ]
      : [])
  ] as const);
</script>

<div class="flex flex-col gap-5">
  <ChoiceGroup
    label={m('voice.preferences.processing')}
    {options}
    value={preferences.microphoneMode}
    onchange={onModeChange}
  />
  <MicrophoneSensitivity {preferences} {level} {unavailable} {onThresholdChange} />
</div>
