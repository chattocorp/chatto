<!-- @component Local video only. The preview owns its stream independently of any call. -->
<script lang="ts">
  import { m } from '$lib/i18n/messages';
  import { getFormattingLocale } from '$lib/i18n/runtime';
  import { getVoiceCallMediaDeviceErrorMessage } from '$lib/state/server/voiceCall.svelte';
  import { Hint, LoadingFog } from '$lib/ui';
  import { Button, Checkbox } from '$lib/ui/form';

  let { deviceId, onAccess }: { deviceId: string; onAccess: () => void } = $props();
  let open = $state(false);
  let settings = $state.raw<MediaTrackSettings>();
  let mirror = $state<boolean>();
  let failure = $state<{ deviceId: string; message: string }>();
  const mirrored = $derived(mirror ?? settings?.facingMode !== 'environment');

  // The attachment runs again when the picker changes. Stop the previous stream
  // before requesting another, including streams granted after cancellation.
  function attachCamera(video: HTMLVideoElement) {
    const selected = deviceId;
    let disposed = false;
    let stream: MediaStream | undefined;
    settings = undefined;

    function fail(error: unknown) {
      if (disposed) return;
      failure = {
        deviceId: selected,
        message: getVoiceCallMediaDeviceErrorMessage('camera', error, 'enable')
      };
      open = false;
    }

    async function start() {
      const capture = await navigator.mediaDevices.getUserMedia({
        audio: false,
        video: {
          ...(selected ? { deviceId: { exact: selected } } : {}),
          width: { ideal: 1280 },
          height: { ideal: 720 },
          frameRate: { ideal: 30 }
        }
      });
      if (disposed) {
        capture.getTracks().forEach((track) => track.stop());
        return;
      }
      stream = capture;
      const [track] = capture.getVideoTracks();
      if (!track || track.readyState === 'ended') throw new DOMException('', 'NotFoundError');
      track.addEventListener('ended', fail, { once: true });
      video.srcObject = capture;
      onAccess();
      await video.play();
      if (!disposed) settings = track.getSettings();
    }

    void start().catch(fail);
    return () => {
      disposed = true;
      video.srcObject = null;
      stream?.getTracks().forEach((track) => {
        track.removeEventListener('ended', fail);
        track.stop();
      });
    };
  }
</script>

<svelte:window onpagehide={() => (open = false)} />

<div class="flex flex-col gap-3">
  {#if open}
    <div class="relative aspect-video overflow-hidden rounded-md bg-black">
      <video
        {@attach attachCamera}
        class={['h-full w-full object-contain', mirrored && '-scale-x-100']}
        aria-label={m('voice.preferences.preview_camera')}
        muted
        playsinline
        autoplay
      ></video>
      {#if !settings}<LoadingFog class="absolute inset-0" />{/if}
    </div>
    {#if settings}
      <Checkbox
        id="mirror-preview"
        label={m('voice.preferences.mirror_preview')}
        bind:checked={() => mirrored, (value) => (mirror = value)}
      />
      {#if (settings.width && settings.height) || settings.frameRate}
        <details class="text-sm text-muted">
          <summary class="cursor-pointer">{m('voice.preferences.capture_details')}</summary>
          <div class="mt-1 flex flex-wrap gap-3">
            {#if settings.width && settings.height}<bdi dir="ltr"
                >{settings.width} × {settings.height}</bdi
              >{/if}
            {#if settings.frameRate}<span
                >{m('voice.preferences.frame_rate', {
                  rate: settings.frameRate.toLocaleString(getFormattingLocale(), {
                    maximumFractionDigits: 2
                  })
                })}</span
              >{/if}
          </div>
        </details>
      {/if}
    {/if}
  {/if}
  <div class="flex flex-wrap items-center gap-3">
    <Button
      variant="secondary"
      onclick={() => {
        failure = undefined;
        open = !open;
      }}
    >
      <span class="iconify icon-[uil--video]" aria-hidden="true"></span>
      {open ? m('voice.preferences.stop_preview') : m('voice.preferences.preview_camera')}
    </Button>
    {#if open}<span class="text-sm text-muted">{m('voice.preferences.private_preview')}</span>{/if}
  </div>
  {#if failure?.deviceId === deviceId}<Hint>{failure.message}</Hint>{/if}
</div>
