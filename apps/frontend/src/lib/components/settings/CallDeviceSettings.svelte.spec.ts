import '../../../app.css';
import { userEvent } from 'vitest/browser';
import { tick } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { MicrophoneProcessor } from '$lib/audio/microphoneProcessor';
import { CallPreferencesState } from '$lib/state/servers/callPreferences.svelte';
import CallDeviceSettings from './CallDeviceSettings.svelte';

const visibleCamera = {
  kind: 'videoinput',
  deviceId: 'camera',
  label: 'Camera'
} as MediaDeviceInfo;

const visibleMicrophone = {
  kind: 'audioinput',
  deviceId: 'microphone',
  label: 'Microphone'
} as MediaDeviceInfo;

class StubRecorder {
  state: RecordingState = 'inactive';
  ondataavailable: ((event: BlobEvent) => void) | null = null;
  onstop: ((event: Event) => void) | null = null;

  constructor(readonly stream: MediaStream) {}

  start(): void {
    this.state = 'recording';
  }

  stop(): void {
    this.state = 'inactive';
    queueMicrotask(() => {
      this.ondataavailable?.({ data: new Blob(['sample'], { type: 'audio/webm' }) } as BlobEvent);
      this.onstop?.(new Event('stop'));
    });
  }
}

describe('Call device settings', () => {
  beforeEach(() => {
    localStorage.clear();
    vi.stubGlobal('MediaRecorder', StubRecorder);
  });
  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it.each([
    ['Microphone', 'microphone', 'microphone'],
    ['Speaker', 'speaker', 'speaker'],
    ['Camera', 'camera', 'camera']
  ] as const)(
    'commits %s chosen by clicking the enhanced native picker',
    async (label, id, field) => {
      vi.spyOn(navigator.mediaDevices, 'enumerateDevices').mockResolvedValue([
        visibleCamera,
        visibleMicrophone,
        { kind: 'audiooutput', deviceId: 'speaker', label: 'Speaker' } as MediaDeviceInfo
      ]);
      const preferences = new CallPreferencesState('pointer-device-selection');
      const screen = await render(CallDeviceSettings, { preferences });
      const control = screen.getByRole('combobox', { name: label, exact: true });
      await control.click();
      await control.getByRole('option', { name: label, exact: true }).click();
      await expect.element(control).toHaveValue(id);
      expect(control.element().matches(':open')).toBe(false);
      expect(preferences[field]).toBe(id);
      expect(new CallPreferencesState('pointer-device-selection')[field]).toBe(id);
      await control.click();
      await control.getByRole('option', { name: 'System default' }).click();
      await expect.element(control).toHaveValue('');
      expect(new CallPreferencesState('pointer-device-selection')[field]).toBe('');
    }
  );

  it('saves each device selection and retains a removed camera as unavailable', async () => {
    const speaker = {
      kind: 'audiooutput',
      deviceId: 'speaker',
      label: 'Speakers'
    } as MediaDeviceInfo;
    const enumerate = vi
      .spyOn(navigator.mediaDevices, 'enumerateDevices')
      .mockResolvedValue([visibleCamera, visibleMicrophone, speaker]);
    vi.spyOn(HTMLMediaElement.prototype, 'setSinkId').mockResolvedValue();
    const preferences = new CallPreferencesState('select-devices');
    const screen = await render(CallDeviceSettings, { preferences });
    await screen
      .getByRole('combobox', { name: 'Microphone', exact: true })
      .selectOptions('microphone');
    await screen.getByRole('combobox', { name: 'Speaker', exact: true }).selectOptions('speaker');
    const camera = screen.getByRole('combobox', { name: 'Camera', exact: true });
    await camera.selectOptions('camera');
    const saved = new CallPreferencesState('select-devices');
    expect([saved.microphone, saved.speaker, saved.camera]).toEqual([
      'microphone',
      'speaker',
      'camera'
    ]);
    enumerate.mockResolvedValue([visibleMicrophone, speaker]);
    navigator.mediaDevices.dispatchEvent(new Event('devicechange'));
    await expect
      .element(camera.getByRole('option', { name: 'Saved device unavailable' }))
      .toBeInTheDocument();
    await expect.element(camera).toHaveValue('camera');
    await camera.selectOptions('');
    expect(preferences.camera).toBe('');
  });

  it('shows the applied in-call device and restores it after a failed switch', async () => {
    vi.spyOn(navigator.mediaDevices, 'enumerateDevices').mockResolvedValue([visibleMicrophone]);
    const preferences = new CallPreferencesState('committed-device');
    const screen = await render(CallDeviceSettings, {
      preferences,
      inCall: true,
      onDeviceChange: async (kind, value) => {
        if (!value) throw new Error('Switch failed');
        preferences.setDevice(kind, value);
      }
    });
    const microphone = screen.getByRole('combobox', { name: 'Microphone', exact: true });
    await microphone.selectOptions('microphone');
    await expect.element(microphone).toHaveValue('microphone');
    await microphone.selectOptions('');
    await expect.element(microphone).toBeEnabled();
    await expect.element(microphone).toHaveValue('microphone');
    expect(preferences.microphone).toBe('microphone');
  });

  it('disables speaker selection when the browser has no output routing', async () => {
    vi.spyOn(navigator.mediaDevices, 'enumerateDevices').mockResolvedValue([
      visibleCamera,
      visibleMicrophone
    ]);
    const mediaSink = Object.getOwnPropertyDescriptor(HTMLMediaElement.prototype, 'setSinkId');
    const audioSink = Object.getOwnPropertyDescriptor(AudioContext.prototype, 'setSinkId');
    Reflect.deleteProperty(HTMLMediaElement.prototype, 'setSinkId');
    Reflect.deleteProperty(AudioContext.prototype, 'setSinkId');
    const screen = await render(CallDeviceSettings, {
      preferences: new CallPreferencesState('no-output-routing')
    });
    try {
      const speaker = screen.getByRole('combobox', { name: 'Speaker', exact: true });
      await expect.element(speaker).toBeDisabled();
      await expect.element(speaker).toHaveAttribute('aria-describedby', 'call-speaker-description');
    } finally {
      await screen.unmount();
      if (mediaSink) Object.defineProperty(HTMLMediaElement.prototype, 'setSinkId', mediaSink);
      if (audioSink) Object.defineProperty(AudioContext.prototype, 'setSinkId', audioSink);
    }
  });

  it('persists threshold changes made with the keyboard', async () => {
    vi.spyOn(navigator.mediaDevices, 'enumerateDevices').mockResolvedValue([
      visibleCamera,
      visibleMicrophone
    ]);
    const preferences = new CallPreferencesState('threshold-control');
    const screen = await render(CallDeviceSettings, { preferences });
    const slider = screen.container.querySelector<HTMLInputElement>('input[type=range]')!;
    slider.focus();
    await userEvent.keyboard('{Home}{ArrowRight}');
    expect(new CallPreferencesState('threshold-control').microphoneThreshold).toBe(-59);
  });

  it('routes in-call microphone changes through the active call instead of only saving a preference', async () => {
    vi.spyOn(navigator.mediaDevices, 'enumerateDevices').mockResolvedValue([visibleMicrophone]);
    const preferences = new CallPreferencesState('active-device-switch');
    const change = vi.fn(async () => {});
    const screen = await render(CallDeviceSettings, {
      preferences,
      inCall: true,
      onDeviceChange: change
    });
    await screen
      .getByRole('combobox', { name: 'Microphone', exact: true })
      .selectOptions('microphone');
    expect(change).toHaveBeenCalledWith('audioinput', 'microphone');
    // The call persists a successful switch; a failed switch must not claim this device.
    expect(preferences.microphone).toBe('');
    await expect
      .element(screen.getByRole('combobox', { name: 'Microphone', exact: true }))
      .toHaveValue('');
  });

  it('shows remembered unavailable devices without requesting capture', async () => {
    vi.spyOn(navigator.mediaDevices, 'enumerateDevices').mockResolvedValue([
      visibleCamera,
      visibleMicrophone
    ]);
    const capture = vi.spyOn(navigator.mediaDevices, 'getUserMedia');
    const preferences = new CallPreferencesState('settings-test');
    preferences.setDevice('audioinput', 'missing');
    const screen = await render(CallDeviceSettings, { preferences });
    await expect
      .element(screen.getByRole('option', { name: 'System default (Saved device unavailable)' }))
      .toBeInTheDocument();
    expect(capture).not.toHaveBeenCalled();
    await screen.getByText('Join calls with microphone muted', { exact: true }).click();
    expect(new CallPreferencesState('settings-test').joinMuted).toBe(true);
    await screen.getByRole('combobox', { name: 'Microphone', exact: true }).selectOptions('');
    expect(new CallPreferencesState('settings-test').microphone).toBe('');
  });

  it('tests with default audio when saved devices are absent and retains them when they return', async () => {
    const enumerate = vi
      .spyOn(navigator.mediaDevices, 'enumerateDevices')
      .mockResolvedValue([visibleCamera, visibleMicrophone]);
    const context = new AudioContext();
    const stream = context.createMediaStreamDestination().stream;
    const capture = vi.spyOn(navigator.mediaDevices, 'getUserMedia').mockResolvedValue(stream);
    const sink = vi.spyOn(HTMLMediaElement.prototype, 'setSinkId').mockResolvedValue();
    const preferences = new CallPreferencesState('missing-test-devices');
    preferences.setDevice('audioinput', 'missing-mic');
    preferences.setDevice('audiooutput', 'missing-speaker');
    preferences.setMicrophoneMode('standard');
    const screen = await render(CallDeviceSettings, { preferences });
    try {
      const microphone = screen.getByRole('combobox', { name: 'Microphone', exact: true });
      await expect
        .element(microphone)
        .toMatchTextContent('System default (Saved device unavailable)');
      await screen.getByRole('button', { name: 'Start microphone test' }).click();
      await expect
        .element(screen.getByRole('button', { name: 'Stop and play' }))
        .toBeInTheDocument();
      expect(capture).toHaveBeenCalledWith(
        expect.objectContaining({
          audio: expect.objectContaining({ deviceId: { ideal: 'missing-mic' } })
        })
      );
      expect(sink).not.toHaveBeenCalled();
      expect(preferences.microphone).toBe('missing-mic');
      expect(preferences.speaker).toBe('missing-speaker');

      enumerate.mockResolvedValue([
        visibleCamera,
        { ...visibleMicrophone, deviceId: 'missing-mic', label: 'Returned microphone' }
      ]);
      navigator.mediaDevices.dispatchEvent(new Event('devicechange'));
      await expect
        .element(microphone.getByRole('option', { name: 'Returned microphone' }))
        .toBeInTheDocument();
      await expect.element(microphone).toHaveValue('missing-mic');
      expect(capture).toHaveBeenCalledOnce();
    } finally {
      await screen.unmount();
      await context.close();
    }
  });

  it('keeps silent recording active when the device list refreshes', async () => {
    const enumerate = vi
      .spyOn(navigator.mediaDevices, 'enumerateDevices')
      .mockImplementation(async () => [visibleCamera, visibleMicrophone]);
    const context = new AudioContext();
    const oscillator = context.createOscillator();
    const destination = context.createMediaStreamDestination();
    oscillator.connect(destination);
    oscillator.start();
    vi.spyOn(navigator.mediaDevices, 'getUserMedia').mockImplementation(async () => {
      await context.resume();
      return destination.stream;
    });
    const monitor = vi.spyOn(MicrophoneProcessor.prototype, 'connectMonitor');
    const play = vi.spyOn(HTMLMediaElement.prototype, 'play').mockResolvedValue();
    vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:microphone-test');
    const preferences = new CallPreferencesState('playback-refresh');
    preferences.setMicrophoneMode('boost');
    const screen = await render(CallDeviceSettings, { preferences });
    try {
      await screen.getByRole('button', { name: 'Start microphone test' }).click();
      await expect
        .element(screen.getByRole('button', { name: 'Stop and play' }))
        .toBeInTheDocument();
      expect(monitor).not.toHaveBeenCalled();
      expect(play).not.toHaveBeenCalled();
      const callsBefore = enumerate.mock.calls.length;
      navigator.mediaDevices.dispatchEvent(new Event('devicechange'));
      await vi.waitFor(() => expect(enumerate.mock.calls.length).toBeGreaterThan(callsBefore));
      await tick();
      expect(destination.stream.getAudioTracks()[0].readyState).toBe('live');
      expect(play).not.toHaveBeenCalled();
      await screen.getByRole('button', { name: 'Stop and play' }).click();
      await vi.waitFor(() => expect(play).toHaveBeenCalledOnce());
      expect(destination.stream.getAudioTracks()[0].readyState).toBe('ended');
    } finally {
      await screen.unmount();
      oscillator.stop();
      await context.close();
    }
  });

  it('requests camera access directly when camera names are hidden and releases it immediately', async () => {
    vi.spyOn(navigator.mediaDevices, 'enumerateDevices').mockResolvedValue([visibleMicrophone]);
    const stop = vi.fn();
    const capture = vi
      .spyOn(navigator.mediaDevices, 'getUserMedia')
      .mockResolvedValue({ getTracks: () => [{ stop }] } as unknown as MediaStream);
    const screen = await render(CallDeviceSettings, {
      preferences: new CallPreferencesState('discover')
    });
    await vi.waitFor(() => expect(capture).toHaveBeenCalledWith({ video: true, audio: false }));
    expect(stop).toHaveBeenCalledOnce();
    expect(screen.container.textContent).not.toContain('Show cameras');
  });

  it('requests microphone access when only camera names are visible and refreshes audio choices', async () => {
    const enumerate = vi
      .spyOn(navigator.mediaDevices, 'enumerateDevices')
      .mockResolvedValueOnce([visibleCamera])
      .mockResolvedValue([
        visibleCamera,
        visibleMicrophone,
        { kind: 'audiooutput', deviceId: 'speaker', label: 'Speakers' } as MediaDeviceInfo
      ]);
    const stop = vi.fn();
    const capture = vi
      .spyOn(navigator.mediaDevices, 'getUserMedia')
      .mockResolvedValue({ getTracks: () => [{ stop }] } as unknown as MediaStream);
    const screen = await render(CallDeviceSettings, {
      preferences: new CallPreferencesState('audio-discovery')
    });
    await expect
      .element(screen.getByRole('option', { name: 'Speakers', exact: true }))
      .toBeInTheDocument();
    await expect
      .element(screen.getByRole('option', { name: 'Microphone', exact: true }))
      .toBeInTheDocument();
    expect(capture).toHaveBeenCalledExactlyOnceWith({
      audio: expect.objectContaining({ autoGainControl: true }),
      video: false
    });
    expect(stop).toHaveBeenCalledOnce();
    expect(enumerate).toHaveBeenCalledTimes(2);
  });

  it.each(['NotAllowedError', 'NotFoundError'])(
    'still discovers audio when camera capture fails with %s',
    async (name) => {
      vi.spyOn(navigator.mediaDevices, 'enumerateDevices')
        .mockResolvedValueOnce([])
        .mockResolvedValue([visibleMicrophone]);
      const stop = vi.fn();
      const capture = vi
        .spyOn(navigator.mediaDevices, 'getUserMedia')
        .mockResolvedValueOnce({ getTracks: () => [{ stop }] } as unknown as MediaStream)
        .mockRejectedValueOnce(new DOMException('Camera unavailable', name));
      const screen = await render(CallDeviceSettings, {
        preferences: new CallPreferencesState('no-camera')
      });
      await vi.waitFor(() => expect(capture).toHaveBeenCalledTimes(2));
      await expect
        .element(screen.getByRole('option', { name: 'Microphone', exact: true }))
        .toBeInTheDocument();
      expect(stop).toHaveBeenCalledOnce();
    }
  );

  it('continues camera discovery after microphone permission is denied', async () => {
    vi.spyOn(navigator.mediaDevices, 'enumerateDevices')
      .mockResolvedValueOnce([])
      .mockResolvedValue([visibleCamera]);
    const stop = vi.fn();
    const capture = vi
      .spyOn(navigator.mediaDevices, 'getUserMedia')
      .mockRejectedValueOnce(new DOMException('Permission denied', 'NotAllowedError'))
      .mockResolvedValueOnce({ getTracks: () => [{ stop }] } as unknown as MediaStream);
    const screen = await render(CallDeviceSettings, {
      preferences: new CallPreferencesState('denied-mic')
    });
    await expect
      .element(screen.getByRole('option', { name: 'Camera', exact: true }))
      .toBeInTheDocument();
    expect(capture).toHaveBeenCalledTimes(2);
    expect(stop).toHaveBeenCalledOnce();
    await expect.element(screen.getByText('Could not access a media device.')).toBeInTheDocument();
  });

  it('releases late discovery capture without requesting camera access after navigation', async () => {
    vi.spyOn(navigator.mediaDevices, 'enumerateDevices').mockResolvedValue([]);
    let resolve!: (stream: MediaStream) => void;
    const capture = vi.spyOn(navigator.mediaDevices, 'getUserMedia').mockImplementation(
      () =>
        new Promise((done) => {
          resolve = done;
        })
    );
    const screen = await render(CallDeviceSettings, {
      preferences: new CallPreferencesState('late-discovery')
    });
    await vi.waitFor(() => expect(capture).toHaveBeenCalledOnce());
    await screen.unmount();
    const stop = vi.fn();
    resolve({ getTracks: () => [{ stop }] } as unknown as MediaStream);
    await vi.waitFor(() => expect(stop).toHaveBeenCalledOnce());
    expect(capture).toHaveBeenCalledOnce();
  });

  it('does not request discovery access during a call', async () => {
    vi.spyOn(navigator.mediaDevices, 'enumerateDevices').mockResolvedValue([]);
    const capture = vi.spyOn(navigator.mediaDevices, 'getUserMedia');
    await render(CallDeviceSettings, {
      preferences: new CallPreferencesState('busy-discovery'),
      inCall: true
    });
    await tick();
    expect(capture).not.toHaveBeenCalled();
  });

  it('blocks microphone testing during a call', async () => {
    vi.spyOn(navigator.mediaDevices, 'enumerateDevices').mockResolvedValue([
      visibleCamera,
      visibleMicrophone
    ]);
    const screen = await render(CallDeviceSettings, {
      preferences: new CallPreferencesState('busy'),
      inCall: true
    });
    await expect
      .element(screen.getByRole('button', { name: 'Start microphone test' }))
      .toBeDisabled();
  });

  it('releases capture that resolves after the settings page closes', async () => {
    vi.spyOn(navigator.mediaDevices, 'enumerateDevices').mockResolvedValue([
      visibleCamera,
      visibleMicrophone
    ]);
    let resolve!: (stream: MediaStream) => void;
    vi.spyOn(navigator.mediaDevices, 'getUserMedia').mockImplementation(
      () =>
        new Promise((done) => {
          resolve = done;
        })
    );
    const stop = vi.fn();
    const screen = await render(CallDeviceSettings, {
      preferences: new CallPreferencesState('close')
    });
    await screen.getByRole('button', { name: 'Start microphone test' }).click();
    await screen.unmount();
    resolve({ getTracks: () => [{ stop }] } as unknown as MediaStream);
    await vi.waitFor(() => expect(stop).toHaveBeenCalledOnce());
  });
});

it('keeps the noise gate visible and independent of default-off voice boosting', async () => {
  vi.spyOn(navigator.mediaDevices, 'enumerateDevices').mockResolvedValue([
    visibleCamera,
    visibleMicrophone
  ]);
  const preferences = new CallPreferencesState('voice-ui');
  preferences.setMicrophoneThreshold(-30);
  const screen = await render(CallDeviceSettings, { preferences });
  const standard = screen.getByRole('radio', { name: /^Standard/ });
  await expect.element(standard).toHaveAttribute('aria-checked', 'true');
  standard.element().focus();
  await userEvent.keyboard('{ArrowDown}');
  expect(new CallPreferencesState('voice-ui').voiceBoosting).toBe(true);
  expect(preferences.microphoneProcessing.effects.compressor).toBe(true);
  await screen.getByRole('radio', { name: /^Unprocessed/ }).click();
  expect(new CallPreferencesState('voice-ui').microphoneMode).toBe('unprocessed');
  expect(preferences.microphoneThreshold).toBe(-60);
  expect(screen.container.querySelector('input[type=range]')).toBeNull();
  await expect.element(screen.getByRole('meter')).toBeInTheDocument();
  await standard.click();
  expect(new CallPreferencesState('voice-ui').voiceBoosting).toBe(false);
  expect(preferences.microphoneProcessing.effects.treble).toBe(0);
  expect(preferences.microphoneThreshold).toBe(-30);
  expect(screen.container.querySelectorAll('input[type=range]')).toHaveLength(1);
});

it('disables voice boosting when processing is unavailable', async () => {
  vi.spyOn(navigator.mediaDevices, 'enumerateDevices').mockResolvedValue([
    visibleCamera,
    visibleMicrophone
  ]);
  const screen = await render(CallDeviceSettings, {
    preferences: new CallPreferencesState('unavailable-voice'),
    inCall: true,
    gateUnavailable: true
  });
  await expect.element(screen.getByRole('radio', { name: /^Voice Boost/ })).not.toBeInTheDocument();
});

it('switches the selected test output without stopping capture or requiring another Start click', async () => {
  const context = new AudioContext();
  const stream = context.createMediaStreamDestination().stream;
  const preferences = new CallPreferencesState('live-output');
  preferences.setMicrophoneMode('boost');
  const capture = vi.spyOn(navigator.mediaDevices, 'getUserMedia').mockResolvedValue(stream);
  const sink = vi.spyOn(HTMLMediaElement.prototype, 'setSinkId').mockResolvedValue(undefined);
  vi.spyOn(navigator.mediaDevices, 'enumerateDevices').mockResolvedValue([
    visibleCamera,
    visibleMicrophone,
    { kind: 'audiooutput', deviceId: 'headphones', label: 'Headphones' } as MediaDeviceInfo
  ]);
  const screen = await render(CallDeviceSettings, { preferences });
  try {
    await screen.getByRole('button', { name: 'Start microphone test' }).click();
    await expect.element(screen.getByRole('button', { name: 'Stop and play' })).toBeInTheDocument();
    await expect
      .element(screen.getByText('Waiting for microphone access…'))
      .not.toBeInTheDocument();
    await screen
      .getByRole('combobox', { name: 'Speaker', exact: true })
      .selectOptions('headphones');
    await vi.waitFor(() => expect(sink).toHaveBeenLastCalledWith('headphones'));
    await vi.waitFor(() => expect(preferences.speaker).toBe('headphones'));
    expect(capture).toHaveBeenCalledOnce();
    expect(stream.getAudioTracks()[0].readyState).toBe('live');
    await expect.element(screen.getByRole('button', { name: 'Stop and play' })).toBeInTheDocument();
    await screen.getByRole('combobox', { name: 'Speaker', exact: true }).selectOptions('');
    await vi.waitFor(() => expect(sink).toHaveBeenLastCalledWith(''));
    expect(capture).toHaveBeenCalledOnce();
  } finally {
    await screen.unmount();
    await context.close();
    vi.restoreAllMocks();
  }
});

it('lets the call own Boost changes and allows disabling a failed processor', async () => {
  const preferences = new CallPreferencesState('call-boost-toggle');
  preferences.setMicrophoneMode('boost');
  const change = vi.fn(async (mode: typeof preferences.microphoneMode) =>
    preferences.setMicrophoneMode(mode)
  );
  const screen = await render(CallDeviceSettings, {
    preferences,
    inCall: true,
    gateUnavailable: true,
    onModeChange: change
  });
  await screen.getByRole('radio', { name: /^Standard/ }).click();
  expect(change).toHaveBeenCalledWith('standard');
  expect(preferences.voiceBoosting).toBe(false);
});

it('routes independent gate changes through the active call and keeps Off available after a failure', async () => {
  vi.spyOn(navigator.mediaDevices, 'enumerateDevices').mockResolvedValue([
    visibleCamera,
    visibleMicrophone
  ]);
  const preferences = new CallPreferencesState('active-gate');
  preferences.setMicrophoneThreshold(-30);
  const change = vi.fn(async (value: number) => preferences.setMicrophoneThreshold(value));
  const screen = await render(CallDeviceSettings, {
    preferences,
    inCall: true,
    gateUnavailable: true,
    onThresholdChange: change
  });
  const slider = screen.getByRole('slider', { name: 'Noise gate threshold' });
  await expect.element(slider).toBeEnabled();
  slider.element().focus();
  await userEvent.keyboard('{Home}');
  expect(change).toHaveBeenCalledWith(-60);
  expect(preferences.microphoneThreshold).toBe(-60);
  expect(preferences.voiceBoosting).toBe(false);
});

it('restarts an active test with browser processing off when switching to Unprocessed', async () => {
  const context = new AudioContext();
  const first = context.createMediaStreamDestination().stream;
  const second = context.createMediaStreamDestination().stream;
  vi.spyOn(navigator.mediaDevices, 'enumerateDevices').mockResolvedValue([
    visibleCamera,
    visibleMicrophone
  ]);
  const capture = vi
    .spyOn(navigator.mediaDevices, 'getUserMedia')
    .mockResolvedValueOnce(first)
    .mockResolvedValueOnce(second);
  const preferences = new CallPreferencesState('switch-test-mode');
  const screen = await render(CallDeviceSettings, { preferences });
  try {
    await screen.getByRole('button', { name: 'Start microphone test' }).click();
    await expect.element(screen.getByRole('button', { name: 'Stop and play' })).toBeInTheDocument();
    await screen.getByRole('radio', { name: /^Unprocessed/ }).click();
    await vi.waitFor(() =>
      expect(capture).toHaveBeenLastCalledWith({
        audio: expect.objectContaining({
          autoGainControl: false,
          echoCancellation: false,
          noiseSuppression: false,
          voiceIsolation: false
        }),
        video: false
      })
    );
    expect(first.getAudioTracks()[0].readyState).toBe('ended');
    await expect.element(screen.getByRole('button', { name: 'Stop and play' })).toBeInTheDocument();
  } finally {
    await screen.unmount();
    await context.close();
    vi.restoreAllMocks();
  }
});

describe('Local camera preview', () => {
  beforeEach(() => {
    localStorage.clear();
    vi.spyOn(navigator.mediaDevices, 'enumerateDevices').mockResolvedValue([
      visibleMicrophone,
      visibleCamera
    ]);
    vi.spyOn(HTMLMediaElement.prototype, 'play').mockResolvedValue(undefined);
  });
  afterEach(() => vi.restoreAllMocks());

  function camera(facingMode = 'user') {
    const stream = document.createElement('canvas').captureStream(30);
    const [track] = stream.getVideoTracks();
    vi.spyOn(track, 'getSettings').mockReturnValue({
      width: 1280,
      height: 720,
      frameRate: 29.97,
      facingMode
    });
    return { stream, track };
  }

  it('only opens video on request, mirrors locally and switches the active preview', async () => {
    const first = camera();
    const next = camera('environment');
    const capture = vi
      .spyOn(navigator.mediaDevices, 'getUserMedia')
      .mockResolvedValueOnce(first.stream)
      .mockResolvedValueOnce(next.stream);
    const screen = await render(CallDeviceSettings, {
      preferences: new CallPreferencesState('preview')
    });
    const picker = screen.getByRole('combobox', { name: 'Camera', exact: true });
    await picker.selectOptions('camera');
    expect(capture).not.toHaveBeenCalled();
    await screen.getByRole('button', { name: 'Preview camera' }).click();
    expect(capture).toHaveBeenCalledWith({
      audio: false,
      video: expect.objectContaining({ deviceId: { exact: 'camera' } })
    });
    const mirror = screen.getByRole('checkbox', { name: 'Mirror preview' });
    await expect.element(mirror).toBeChecked();
    const video = screen.container.querySelector('video')!;
    expect(video.srcObject).toBe(first.stream);
    expect(video.muted).toBe(true);
    await expect.element(screen.getByText('1280 × 720 · 29.97 fps')).toBeVisible();
    await screen.getByText('Mirror preview').click();
    expect(video.classList.contains('-scale-x-100')).toBe(false);
    expect(capture).toHaveBeenCalledOnce();
    await picker.selectOptions('');
    await vi.waitFor(() => expect(video.srcObject).toBe(next.stream));
    expect(first.track.readyState).toBe('ended');
    expect(capture).toHaveBeenCalledTimes(2);
    await screen.getByRole('button', { name: 'Stop preview' }).click();
    expect(next.track.readyState).toBe('ended');
    expect(video.srcObject).toBeNull();
  });

  it.each(['stop', 'navigation', 'call camera'] as const)(
    'releases late camera access after %s',
    async (action) => {
      const { stream, track } = camera();
      let grant!: (stream: MediaStream) => void;
      const capture = vi.spyOn(navigator.mediaDevices, 'getUserMedia').mockImplementation(
        () =>
          new Promise((resolve) => {
            grant = resolve;
          })
      );
      const props = { preferences: new CallPreferencesState('pending-preview'), inCall: true };
      const screen = await render(CallDeviceSettings, props);
      await screen.getByRole('button', { name: 'Preview camera' }).click();
      await vi.waitFor(() => expect(capture).toHaveBeenCalledOnce());
      if (action === 'stop') await screen.getByRole('button', { name: 'Stop preview' }).click();
      else if (action === 'navigation') await screen.unmount();
      else await screen.rerender({ ...props, cameraBusy: true });
      grant(stream);
      await vi.waitFor(() => expect(track.readyState).toBe('ended'));
      expect(HTMLMediaElement.prototype.play).not.toHaveBeenCalled();
    }
  );

  it('recovers after denial, leaves the rear camera unmirrored and handles unplugging', async () => {
    const { stream, track } = camera('environment');
    vi.spyOn(navigator.mediaDevices, 'getUserMedia')
      .mockRejectedValueOnce(new DOMException('', 'NotAllowedError'))
      .mockResolvedValueOnce(stream);
    const screen = await render(CallDeviceSettings, {
      preferences: new CallPreferencesState('retry-preview')
    });
    const start = screen.getByRole('button', { name: 'Preview camera' });
    await start.click();
    const denied = screen.getByText(/Camera access was denied/);
    await expect.element(denied).toBeVisible();
    await screen.getByRole('combobox', { name: 'Camera', exact: true }).selectOptions('camera');
    await expect.element(denied).not.toBeInTheDocument();
    await start.click();
    await expect
      .element(screen.getByRole('checkbox', { name: 'Mirror preview' }))
      .not.toBeChecked();
    track.dispatchEvent(new Event('ended'));
    await expect.element(start).toBeVisible();
    expect(track.readyState).toBe('ended');
  });
});
