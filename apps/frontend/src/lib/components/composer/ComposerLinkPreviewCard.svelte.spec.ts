import '../../../app.css';
import { describe, it, expect, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import type { LinkPreviewView } from '@chatto/client/timeline/linkPreviews';
import ComposerLinkPreviewCard from './ComposerLinkPreviewCard.svelte';

vi.mock('$app/navigation', () => ({ goto: vi.fn(), pushState: vi.fn() }));
vi.mock('$lib/client', async () => (await import('$lib/test-utils/clientMock')).clientMockDefaults);

function preview(o: Partial<LinkPreviewView> = {}): LinkPreviewView {
  return {
    url: 'https://example.com/story',
    title: null,
    description: null,
    imageUrl: null,
    siteName: null,
    embedType: 'generic',
    embedId: null,
    ...o
  };
}

describe('ComposerLinkPreviewCard', () => {
  it('shows the site, title, and thumbnail in one short row without the description', async () => {
    const { container, getByText } = await render(ComposerLinkPreviewCard, {
      preview: preview({
        title: `Story title ${'with many words '.repeat(20)}`,
        description: 'A long description',
        siteName: 'Example',
        imageUrl: 'https://example.com/image.png'
      }),
      onDismiss: vi.fn()
    });

    await expect.element(getByText('Example')).toBeInTheDocument();
    await expect.element(getByText(/^Story title/)).toBeInTheDocument();
    expect(container.textContent).not.toContain('A long description');
    expect(container.querySelector('img')?.getAttribute('src')).toBe(
      'https://example.com/image.png'
    );
    const card = container.querySelector<HTMLElement>('[data-testid="composer-link-preview"]')!;
    expect(card.getBoundingClientRect().height).toBeLessThanOrEqual(72);
  });

  it('shows the host and the path when the preview has no site name or title', async () => {
    const { getByText } = await render(ComposerLinkPreviewCard, {
      preview: preview(),
      onDismiss: vi.fn()
    });

    await expect.element(getByText('example.com', { exact: true })).toBeInTheDocument();
    await expect.element(getByText('example.com/story', { exact: true })).toBeInTheDocument();
  });

  it('shows the fallback icon when the thumbnail fails to load', async () => {
    const { container } = await render(ComposerLinkPreviewCard, {
      preview: preview({ title: 'Story title', imageUrl: 'https://example.com/broken.png' }),
      onDismiss: vi.fn()
    });

    container.querySelector('img')!.dispatchEvent(new Event('error'));

    await expect.poll(() => container.querySelector('img')).toBeNull();
    expect(container.querySelector('a .iconify')).not.toBeNull();
  });

  it.each([
    ['the post', { contentWarning: 'Spoilers' }],
    [
      'the quoted post',
      {
        quotedPost: {
          provider: 'mastodon',
          text: 'Quoted secret',
          contentWarning: 'Spoilers',
          images: []
        }
      }
    ]
  ])('hides the image and text when %s has a content warning', async (_, warning) => {
    const { container, getByText } = await render(ComposerLinkPreviewCard, {
      preview: preview({
        url: 'https://mastodon.example/@alice/1',
        imageUrl: 'https://example.com/sensitive.png',
        socialPost: { provider: 'mastodon', text: 'Secret post text', images: [], ...warning }
      }),
      onDismiss: vi.fn()
    });

    await expect.element(getByText('mastodon.example/@alice/1')).toBeInTheDocument();
    expect(container.querySelector('img')).toBeNull();
    expect(container.textContent).not.toContain('Secret post text');
  });

  it('shows a YouTube preview as a row without loading the player', async () => {
    const { container, getByText } = await render(ComposerLinkPreviewCard, {
      preview: preview({
        url: 'https://www.youtube.com/watch?v=dQw4w9WgXcQ',
        title: 'YouTube Video',
        embedType: 'youtube',
        embedId: 'dQw4w9WgXcQ'
      }),
      onDismiss: vi.fn()
    });

    await expect.element(getByText('YouTube Video')).toBeInTheDocument();
    expect(container.querySelector('iframe')).toBeNull();
  });

  it('calls onDismiss from the dismiss button', async () => {
    const onDismiss = vi.fn();
    const { getByRole } = await render(ComposerLinkPreviewCard, {
      preview: preview({ title: 'Story title' }),
      onDismiss
    });

    await getByRole('button', { name: 'Dismiss preview' }).click();

    expect(onDismiss).toHaveBeenCalledOnce();
  });

  describe('animated media', () => {
    const gif = {
      url: '/assets/server/public/Aoriginalgif01',
      width: 320,
      height: 240,
      animated: true,
      contentType: 'image/gif',
      videoUrl: null
    };

    it('plays the stored GIF while no MP4 exists', async () => {
      const { container } = await render(ComposerLinkPreviewCard, {
        preview: preview({ embedType: 'media', imageUrl: '/still.webp', media: gif }),
        onDismiss: vi.fn()
      });

      expect(container.querySelector('img')?.getAttribute('src')).toBe(gif.url);
      expect(container.querySelector('video')).toBeNull();
    });

    it('plays the converted MP4 as a muted loop', async () => {
      const { container } = await render(ComposerLinkPreviewCard, {
        preview: preview({
          embedType: 'media',
          imageUrl: '/still.webp',
          media: { ...gif, videoUrl: '/assets/server/public/Aconvertedmp41' }
        }),
        onDismiss: vi.fn()
      });

      const video = container.querySelector<HTMLVideoElement>('video[data-autoloop]');
      expect(video?.muted).toBe(true);
      expect(video?.loop).toBe(true);
      expect(video?.querySelector('source')?.getAttribute('src')).toBe(
        '/assets/server/public/Aconvertedmp41'
      );
    });

    it('keeps the still image for a still image link', async () => {
      const { container } = await render(ComposerLinkPreviewCard, {
        preview: preview({
          embedType: 'media',
          imageUrl: '/still.webp',
          media: { ...gif, animated: false }
        }),
        onDismiss: vi.fn()
      });

      expect(container.querySelector('img')?.getAttribute('src')).toBe('/still.webp');
    });
  });
});
