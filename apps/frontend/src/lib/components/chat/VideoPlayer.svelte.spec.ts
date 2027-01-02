import { tick } from 'svelte';
import '../../../app.css';
import { describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { isHLSProvider } from 'vidstack';
import type { MediaPlayerElement } from 'vidstack/elements';
import { VideoProcessingStatus } from '@chatto/client/timeline/messageAttachments';
import VideoPlayer from './VideoPlayer.svelte';
import { fullscreenVideo } from '$lib/state/globals.svelte';

const TRANSPARENT_THUMBNAIL = 'data:image/gif;base64,R0lGODlhAQABAAAAACwAAAAAAQABAAA=';

function renderAutoLoopVideo({
  width,
  height,
  hlsUrl,
  onOpen
}: {
  width: number;
  height: number;
  hlsUrl?: string;
  onOpen?: () => void;
}) {
  return render(VideoPlayer, {
    props: {
      status: VideoProcessingStatus.Completed,
      filename: 'clip.mp4',
      onOpen,
      autoLoop: true,
      hlsUrl,
      variants: [
        {
          url: 'https://chat.example.test/clip.mp4',
          quality: `${height}p`,
          width,
          height,
          size: 1024
        }
      ]
    }
  });
}

function renderPostedVideo({
  width,
  height,
  thumbnailUrl = null,
  onMediaError
}: {
  width: number;
  height: number;
  thumbnailUrl?: string | null;
  onMediaError?: () => void | Promise<string | null>;
}) {
  return render(VideoPlayer, {
    props: {
      status: VideoProcessingStatus.Completed,
      filename: 'clip.mp4',
      width,
      height,
      thumbnailUrl,
      onMediaError,
      variants: [
        {
          url: 'https://chat.example.test/clip.mp4',
          quality: `${height}p`,
          width,
          height,
          size: 1024
        }
      ]
    }
  });
}

function frame(container: HTMLElement): HTMLElement {
  const element = container.querySelector<HTMLElement>('.preview-frame');
  expect(element).not.toBeNull();
  return element!;
}

function video(container: HTMLElement): HTMLVideoElement {
  const element = container.querySelector<HTMLVideoElement>('video[data-autoloop]');
  expect(element).not.toBeNull();
  return element!;
}

async function playerVideo(container: HTMLElement): Promise<HTMLVideoElement> {
  await expect.poll(() => container.querySelector('media-provider video')).toBeTruthy();
  return container.querySelector<HTMLVideoElement>('media-provider video')!;
}

async function mediaPlayer(container: HTMLElement): Promise<HTMLElement> {
  await expect.poll(() => container.querySelector('media-player')).toBeTruthy();
  return container.querySelector<HTMLElement>('media-player')!;
}

async function posterImage(container: HTMLElement): Promise<HTMLImageElement> {
  await expect.poll(() => container.querySelector('.vds-poster img')).toBeTruthy();
  return container.querySelector<HTMLImageElement>('.vds-poster img')!;
}

describe('VideoPlayer', () => {
  it('opens a GIF from its preview without a reader toolbar', async () => {
    const onOpen = vi.fn();
    const view = await renderAutoLoopVideo({ width: 640, height: 480, onOpen });
    const button = view.getByRole('button', { name: 'View clip.mp4' });
    expect(view.container.querySelector('button video[data-autoloop]')).not.toBeNull();
    expect(view.container.querySelector('.preview-actions')).toBeNull();
    await button.click();
    expect(onOpen).toHaveBeenCalledOnce();
  });

  it('prefers the native MP4 loop when both MP4 and HLS exist', async () => {
    const view = await renderAutoLoopVideo({
      width: 640,
      height: 480,
      hlsUrl: 'https://chat.example.test/master.m3u8'
    });
    expect(video(view.container).querySelector('source')?.src).toBe(
      'https://chat.example.test/clip.mp4'
    );
  });

  it('keeps playback controls inside the player without a reader toolbar', async () => {
    const view = await renderPostedVideo({ width: 1280, height: 720 });
    const player = (await mediaPlayer(view.container)) as MediaPlayerElement;
    player.$state.canFullscreen.set(true);
    player.$state.canGoogleCast.set(true);
    player.$state.canPictureInPicture.set(true);
    player.$state.controlsVisible.set(true);
    player.$state.started.set(true);
    await tick();
    expect(view.container.querySelector('.preview-actions')).toBeNull();
    for (const selector of ['.vds-fullscreen-button', '.compact-pip', '.vds-google-cast-button']) {
      await expect.poll(() => player.querySelector(selector)).toBeTruthy();
      await expect
        .poll(() => getComputedStyle(player.querySelector(selector)!).display)
        .not.toBe('none');
    }
  });

  it('aligns compact PiP with Cast and volume controls', async () => {
    const view = await renderPostedVideo({ width: 1280, height: 720 });
    const player = (await mediaPlayer(view.container)) as MediaPlayerElement;
    player.$state.canGoogleCast.set(true);
    player.$state.canPictureInPicture.set(true);
    player.$state.started.set(true);
    player.$state.controlsVisible.set(true);
    await expect.poll(() => player.querySelector('.vds-mute-button')).toBeTruthy();
    await tick();
    const pip = player.querySelector('.compact-pip')!.getBoundingClientRect();
    const volume = player.querySelector('.vds-mute-button')!.getBoundingClientRect();
    const cast = player.querySelector('.vds-google-cast-button')!.getBoundingClientRect();
    expect(pip.top).toBe(volume.top);
    expect(pip.height).toBe(volume.height);
    expect(pip.top).toBe(cast.top);
    expect(pip.right).toBeLessThan(volume.left);
  });

  it('preserves playback time when the player requests fullscreen', async () => {
    const view = await renderPostedVideo({ width: 1280, height: 720 });
    const player = (await mediaPlayer(view.container)) as MediaPlayerElement;
    const media = await playerVideo(view.container);
    vi.spyOn(media, 'pause').mockImplementation(() => {});
    const open = vi.spyOn(fullscreenVideo, 'open').mockImplementation(() => {});
    media.currentTime = 12;
    player.dispatchEvent(
      new CustomEvent('media-enter-fullscreen-request', { bubbles: true, cancelable: true })
    );
    expect(open).toHaveBeenCalledWith(
      { src: 'https://chat.example.test/clip.mp4', type: 'video/mp4' },
      null,
      12,
      null,
      null
    );
  });

  it.each([
    [1280, 720],
    [1080, 1920]
  ])(
    'reserves the %sx%s frame before the player registers and on remount',
    async (width, height) => {
      for (let mount = 0; mount < 2; mount += 1) {
        const view = await renderPostedVideo({ width, height });
        view.container.style.width = '240px';
        const initial = frame(view.container).getBoundingClientRect();
        await mediaPlayer(view.container);
        const ready = frame(view.container).getBoundingClientRect();
        expect(initial.width).toBeCloseTo(ready.width, 0);
        expect(initial.height).toBeCloseTo(ready.height, 0);
        await view.unmount();
      }
    }
  );

  it.each([
    [VideoProcessingStatus.Pending, 'Video queued for processing...'],
    [VideoProcessingStatus.Processing, 'Processing video...']
  ])('keeps the %s fog inside the reserved video frame', async (status, label) => {
    const { container } = await render(VideoPlayer, {
      props: { status, filename: 'clip.mp4', width: 1280, height: 720 }
    });
    const videoFrame = frame(container);
    const fog = container.querySelector<HTMLElement>('[data-loading-fog]');

    expect(videoFrame.getAttribute('style')).toContain('--preview-media-ratio: 480 / 270');
    expect(fog?.getAttribute('aria-label')).toBe(label);
    await expect.poll(() => fog?.getBoundingClientRect().width).toBeGreaterThan(0);
    // The loading canvas fills the content box inside the shared 4px preview rim.
    expect(fog?.getBoundingClientRect().width).toBeCloseTo(videoFrame.clientWidth - 8, 0);
    expect(container.querySelector('.preview-actions')).toBeNull();
    expect(fog?.getBoundingClientRect().height).toBeCloseTo(videoFrame.clientHeight - 8, 0);
  });

  it.each(['video/mp4', 'image/png', 'image/apng'])(
    'loads HLS-only output for %s',
    async (contentType) => {
      const autoLoop = contentType.startsWith('image/');
      const onOpen = vi.fn();
      const { default: Hls } = await import('hls.js');
      // Exercise the real provider and library setup without fetching a fake media URL.
      const loadSource = vi.spyOn(Hls.prototype, 'loadSource').mockImplementation(() => {});
      const hlsUrl = 'https://chat.example.test/assets/hls/a/master.m3u8?access=ticket';
      const rendered = await render(VideoPlayer, {
        props: {
          status: VideoProcessingStatus.Completed,
          filename: 'upload',
          width: 1280,
          height: 720,
          hlsUrl,
          autoLoop,
          onOpen: autoLoop ? onOpen : undefined,
          fallbackUrl: 'https://chat.example.test/original',
          fallbackContentType: contentType
        }
      });
      try {
        const player = (await mediaPlayer(rendered.container)) as MediaPlayerElement;

        await expect
          .poll(() => player.src)
          .toEqual({
            src: hlsUrl,
            type: 'application/vnd.apple.mpegurl'
          });
        expect(player.streamType).toBe('on-demand');
        // Source assignment precedes the async provider and bundled library setup.
        await expect
          .poll(() => isHLSProvider(player.provider) && player.provider.instance !== null)
          .toBe(true);
        expect(loadSource).toHaveBeenCalledWith(hlsUrl);
        if (autoLoop) {
          expect(player.autoPlay).toBe(true);
          // The stubbed playlist cannot fire canplay. Let the provider apply its initial volume.
          const media = await playerVideo(rendered.container);
          media.dispatchEvent(new Event('loadstart'));
          media.dispatchEvent(new Event('canplay'));
          await expect.poll(() => media.muted).toBe(true);
          expect(player.loop).toBe(true);
          player.closest('button')?.click();
          expect(onOpen).toHaveBeenCalledOnce();
        }
      } finally {
        // Vidstack otherwise defers destruction until a later animation frame.
        rendered.container.querySelector<MediaPlayerElement>('media-player')?.destroy();
        await rendered.unmount();
        loadSource.mockRestore();
      }
    }
  );

  it('plays a historical MP4-only video', async () => {
    const { container } = await renderPostedVideo({ width: 1280, height: 720 });
    const player = (await mediaPlayer(container)) as HTMLElement & {
      src?: { src?: string; type?: string };
    };

    await expect.poll(() => player.src?.src).toBe('https://chat.example.test/clip.mp4');
    expect(player.src?.type).toBe('video/mp4');
  });

  it('scales the inline player proportionally in narrow containers', async () => {
    const { container } = await renderPostedVideo({ width: 1280, height: 720 });
    await mediaPlayer(container);
    for (const width of [240, 120, 640]) {
      container.style.width = `${width}px`;
      await expect
        .poll(() => frame(container).getBoundingClientRect().width)
        .toBeLessThanOrEqual(width);
      const bounds = container.querySelector('media-player')!.getBoundingClientRect();
      expect(bounds.height).toBeCloseTo(Math.max(128, (bounds.width * 9) / 16), 0);
    }
  });

  it('frames 16:9 videos as 16:9 embeds', async () => {
    const { container } = await renderAutoLoopVideo({ width: 1600, height: 900 });

    expect(frame(container).getAttribute('style')).toContain('--preview-media-ratio: 480 / 270');
    expect(video(container).className).toContain('h-full');
    expect(video(container).className).toContain('w-full');
  });

  it('preserves 4:3 autoloop videos instead of forcing 16:9', async () => {
    const { container } = await renderAutoLoopVideo({ width: 640, height: 480 });

    expect(frame(container).getAttribute('style')).toContain('--preview-media-ratio: 427 / 320');
  });

  it('preserves near-square posted landscape videos', async () => {
    const { container } = await renderPostedVideo({
      width: 1024,
      height: 768,
      thumbnailUrl: TRANSPARENT_THUMBNAIL
    });

    await mediaPlayer(container);
    const poster = await posterImage(container);

    expect(frame(container).getAttribute('style')).toContain('--preview-media-ratio: 427 / 320');
    expect(getComputedStyle(poster).objectFit).toBe('contain');
  });

  it('preserves near-square posted portrait videos', async () => {
    const { container } = await renderPostedVideo({
      width: 800,
      height: 1000,
      thumbnailUrl: TRANSPARENT_THUMBNAIL
    });

    const player = await mediaPlayer(container);
    const media = await playerVideo(container);
    const poster = await posterImage(container);

    expect(frame(container).getAttribute('style')).toContain('--preview-media-ratio: 256 / 320');
    expect(
      Math.abs(media.getBoundingClientRect().width - player.getBoundingClientRect().width)
    ).toBeLessThanOrEqual(2);
    expect(
      Math.abs(media.getBoundingClientRect().height - player.getBoundingClientRect().height)
    ).toBeLessThanOrEqual(2);
    expect(getComputedStyle(player).aspectRatio).toBe('256 / 320');
    expect(getComputedStyle(media).objectFit).toBe('contain');
    expect(getComputedStyle(poster).objectFit).toBe('contain');
  });

  it('preserves true portrait posted videos', async () => {
    const { container } = await renderPostedVideo({
      width: 1080,
      height: 1920,
      thumbnailUrl: TRANSPARENT_THUMBNAIL
    });

    await mediaPlayer(container);
    const poster = await posterImage(container);

    expect(frame(container).getAttribute('style')).toContain('--preview-media-ratio: 180 / 320');
    expect(getComputedStyle(poster).objectFit).toBe('contain');
  });

  it('preserves exact 2:3 and 3:2 boundary videos', async () => {
    const portrait = await renderPostedVideo({ width: 1000, height: 1500 });
    const landscape = await renderPostedVideo({ width: 1500, height: 1000 });

    await mediaPlayer(portrait.container);
    await mediaPlayer(landscape.container);

    expect(frame(portrait.container).getAttribute('style')).toContain(
      '--preview-media-ratio: 213 / 320'
    );
    expect(frame(landscape.container).getAttribute('style')).toContain(
      '--preview-media-ratio: 480 / 320'
    );
  });

  it('reserves only the space needed for controls at extreme video ratios', async () => {
    const tall = await renderPostedVideo({ width: 100, height: 1000 });
    const wide = await renderPostedVideo({ width: 1000, height: 100 });

    const tallPlayer = await mediaPlayer(tall.container);
    const widePlayer = await mediaPlayer(wide.container);
    const tallMedia = await playerVideo(tall.container);
    const wideMedia = await playerVideo(wide.container);

    expect(frame(tall.container).getAttribute('style')).toContain(
      '--preview-media-ratio: 180 / 320'
    );
    expect(frame(wide.container).getAttribute('style')).toContain(
      '--preview-media-ratio: 480 / 128'
    );
    expect(getComputedStyle(tallPlayer).aspectRatio).toBe('180 / 320');
    expect(getComputedStyle(widePlayer).aspectRatio).toBe('480 / 128');
    expect(getComputedStyle(tallMedia).objectFit).toBe('contain');
    expect(getComputedStyle(wideMedia).objectFit).toBe('contain');
  });

  it.each([
    [3000, 1000, 480, 160],
    [1000, 100, 480, 48],
    [100, 1000, 32, 320]
  ])('fits a %sx%s GIF loop to its source proportions', async (width, height, w, h) => {
    const { container } = await renderAutoLoopVideo({ width, height });
    container.style.width = '640px';
    const bounds = frame(container).getBoundingClientRect();
    const canvas = video(container).getBoundingClientRect();
    expect(bounds.width).toBe(w);
    expect(canvas.height).toBeCloseTo((canvas.width * height) / width, 1);
    expect(bounds.height - canvas.height).toBeCloseTo(10, 1);
    expect(bounds.width - canvas.width).toBe(10);
    expect(bounds.height).toBeLessThanOrEqual(h + 10);
    expect(video(container).controls).toBe(false);
    expect(getComputedStyle(video(container)).objectFit).toBe('contain');
  });

  it('preserves a wide video without a 16:9 canvas', async () => {
    const { container } = await renderPostedVideo({ width: 3000, height: 1000 });
    await mediaPlayer(container);
    expect(frame(container).style.getPropertyValue('--preview-media-ratio').trim()).toBe(
      '480 / 160'
    );
  });

  it.each([
    [10, 1000],
    [1000, 10]
  ])('keeps an inset canvas visible for a %sx%s GIF', async (width, height) => {
    const { container } = await renderAutoLoopVideo({ width, height });
    container.style.width = '640px';
    const bounds = frame(container).getBoundingClientRect();
    const canvas = video(container).getBoundingClientRect();
    expect(bounds.width).toBeGreaterThanOrEqual(24);
    expect(bounds.height).toBeGreaterThanOrEqual(24);
    expect(canvas.width).toBeGreaterThan(0);
    expect(canvas.height).toBeGreaterThan(0);
    expect(getComputedStyle(video(container)).objectFit).toBe('contain');
  });

  it('corrects stale metadata after the browser loads intrinsic video dimensions', async () => {
    const { container } = await renderAutoLoopVideo({ width: 1024, height: 768 });
    const media = video(container);

    expect(frame(container).getAttribute('style')).toContain('--preview-media-ratio: 427 / 320');

    Object.defineProperty(media, 'videoWidth', { configurable: true, value: 1920 });
    Object.defineProperty(media, 'videoHeight', { configurable: true, value: 1080 });
    media.dispatchEvent(new Event('loadedmetadata'));
    await tick();

    expect(frame(container).getAttribute('style')).toContain('--preview-media-ratio: 480 / 270');
  });
});
