import '../../../app.css';
import { describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import ImageViewerModal from './ImageViewerModal.svelte';
import type { ImageViewerModalState } from '$lib/modal';

vi.mock('$app/navigation', () => ({ goto: vi.fn(), pushState: vi.fn() }));

function modal(videoUrl: string | null = null): ImageViewerModalState {
  return {
    type: 'imageViewer',
    src: '/assets/server/public/Aoriginalgif01',
    videoUrl,
    filename: 'cat.gif',
    contentType: 'image/gif',
    alt: 'Cat dance'
  };
}

describe('ImageViewerModal with link-preview media', () => {
  it('shows the stored image and downloads the original', async () => {
    await render(ImageViewerModal, { modal: modal(), onclose: vi.fn() });

    await vi.waitFor(() =>
      expect(document.querySelector('img[alt="Cat dance"]')?.getAttribute('src')).toBe(
        '/assets/server/public/Aoriginalgif01'
      )
    );
    expect(document.querySelector('video')).toBeNull();
    expect(document.querySelector('a[href="/assets/server/public/Aoriginalgif01"]')).not.toBeNull();
  });

  it('plays a converted GIF as a muted loop', async () => {
    await render(ImageViewerModal, {
      modal: modal('/assets/server/public/Aconvertedmp41'),
      onclose: vi.fn()
    });

    await vi.waitFor(() => expect(document.querySelector('video[data-autoloop]')).not.toBeNull());
    const video = document.querySelector<HTMLVideoElement>('video[data-autoloop]');
    expect(video?.muted).toBe(true);
    expect(video?.loop).toBe(true);
    expect(video?.querySelector('source')?.getAttribute('src')).toBe(
      '/assets/server/public/Aconvertedmp41'
    );
  });
});
