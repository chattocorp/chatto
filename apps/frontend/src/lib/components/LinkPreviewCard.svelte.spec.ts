import '../../app.css';
import { afterEach, beforeEach, describe, it, expect, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { userEvent } from 'vitest/browser';
import type { LinkPreviewView } from '@chatto/client/timeline/linkPreviews';
import LinkPreviewCard from './LinkPreviewCard.svelte';

const navigation = vi.hoisted(() => ({
  pushState: vi.fn(),
  goto: vi.fn()
}));

vi.mock('$app/navigation', () => navigation);
vi.mock('$lib/client', async () => ({
  ...(await import('$lib/test-utils/clientMock')).clientMockDefaults,
  serverRegistry: {
    servers: [{ id: 'remote', url: 'https://bar.com' }],
    isOriginServer: () => false,
    getServer: () => ({ id: 'remote', url: 'https://bar.com' })
  }
}));

beforeEach(() => {
  vi.clearAllMocks();
});

afterEach(() => {
  vi.restoreAllMocks();
});

function preview(o: Partial<LinkPreviewView> = {}): LinkPreviewView {
  return {
    url: 'https://example.com',
    title: null,
    description: null,
    imageUrl: null,
    siteName: null,
    embedType: 'generic',
    embedId: null,
    ...o
  };
}

function openContextMenu(container: HTMLElement, selector: string) {
  const surface = container.querySelector(selector);
  if (!surface) throw new Error(`Missing preview surface: ${selector}`);
  surface.dispatchEvent(
    new MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: 20, clientY: 30 })
  );
}

async function menuButton(label: string): Promise<HTMLButtonElement> {
  await vi.waitFor(() => expect(document.body.textContent).toContain(label));
  const button = Array.from(document.querySelectorAll('button')).find(
    (candidate) => candidate.textContent?.trim() === label
  );
  if (!button) throw new Error(`Missing menu button: ${label}`);
  return button;
}

describe('LinkPreviewCard', () => {
  it('keeps overlay actions clear of text in a preview without an image', () => {
    const { container } = render(LinkPreviewCard, {
      preview: preview({
        url: 'https://bar.com/chat/-/overview',
        siteName: 'A very long site name that would run under the actions',
        title: 'Overview'
      }),
      canDelete: true
    });
    const card = container.querySelector<HTMLAnchorElement>('[data-testid="link-preview-card"]')!;
    container.querySelector<HTMLButtonElement>('[aria-label="Delete preview"]')!.focus();
    const actions = container.querySelector('.preview-actions')!.getBoundingClientRect();
    const text = card.querySelector('span')!.getBoundingClientRect();
    expect(text.right).toBeLessThanOrEqual(actions.left);
    const link = card.getBoundingClientRect();
    const target = document.elementFromPoint(link.left + 12, link.top + 12) as HTMLElement;
    expect(target.closest('a')).toBe(card);
    target.click();
    expect(navigation.goto).toHaveBeenCalledWith('/chat/bar.com/overview');
  });

  // Hover styles need a hover pointer; CI's headless browser has none.
  it.skipIf(!matchMedia('(any-hover: hover) and (any-pointer: fine)').matches)(
    'shows preview actions with a mouse only on hover or keyboard focus',
    async () => {
      const { container } = render(LinkPreviewCard, {
        preview: preview({
          title: 'Example',
          imageUrl: 'data:image/gif;base64,R0lGODlhAQABAAAAACw='
        }),
        canDelete: true
      });
      const card = container.querySelector<HTMLElement>('[data-testid="link-preview-card"]')!;
      const actions = container.querySelector<HTMLElement>('.preview-actions')!;
      const opacity = () => getComputedStyle(actions).opacity;
      await userEvent.unhover(card);
      await expect.poll(opacity).toBe('0');
      await userEvent.hover(card);
      await expect.poll(opacity).toBe('1');
      await userEvent.unhover(card);
      await expect.poll(opacity).toBe('0');
      // Keyboard focus reveals the actions without a pointer.
      card.focus();
      await userEvent.tab();
      expect(document.activeElement?.getAttribute('aria-label')).toBe('Delete preview');
      await expect.poll(opacity).toBe('1');
    }
  );

  it('dismisses from the toolbar without activating the preview link', () => {
    const onDismiss = vi.fn();
    const { container } = render(LinkPreviewCard, {
      preview: preview({ title: 'Example' }),
      onDismiss
    });
    const button = container.querySelector<HTMLButtonElement>('[aria-label="Dismiss preview"]')!;
    expect(button.closest('a')).toBeNull();
    expect(button.closest('.preview-actions')).not.toBeNull();
    button.click();
    expect(onDismiss).toHaveBeenCalledOnce();
    expect(navigation.goto).not.toHaveBeenCalled();
  });

  it('rewrites Chatto links embedded in social previews', () => {
    const { container } = render(LinkPreviewCard, {
      props: {
        preview: preview({
          socialPost: {
            provider: 'mastodon',
            text: 'Read more',
            images: [],
            externalLink: { url: 'https://bar.com/chat/-/search?q=hello', title: 'Search' }
          }
        })
      }
    });
    const anchor = container.querySelector<HTMLAnchorElement>(
      '[href="/chat/bar.com/search?q=hello"]'
    )!;
    expect(anchor).not.toBeNull();
    anchor.click();
    expect(navigation.goto).toHaveBeenCalledWith('/chat/bar.com/search?q=hello');
  });
  it('uses local routing for both preview clicks and Open link', async () => {
    const { container } = render(LinkPreviewCard, {
      props: {
        preview: preview({ url: 'https://bar.com/chat/-/overview', title: 'Overview' }),
        canDelete: true
      }
    });
    const card = container.querySelector<HTMLAnchorElement>('[data-testid="link-preview-card"]')!;
    expect(card.getAttribute('href')).toBe('/chat/bar.com/overview');
    card.click();
    expect(navigation.goto).toHaveBeenCalledWith('/chat/bar.com/overview');
    navigation.goto.mockClear();
    openContextMenu(container, '[data-testid="link-preview-card"]');
    (await menuButton('Open link')).click();
    expect(navigation.goto).toHaveBeenCalledWith('/chat/bar.com/overview');
  });
  it('renders nothing when no metadata is available', () => {
    const { container } = render(LinkPreviewCard, {
      props: { preview: preview() }
    });
    expect(container.querySelector('[data-testid="link-preview-card"]')).toBeNull();
  });

  it('renders the card when only a title is present', () => {
    const { container } = render(LinkPreviewCard, {
      props: { preview: preview({ title: 'Hello' }) }
    });
    const card = container.querySelector('[data-testid="link-preview-card"]');
    expect(card).not.toBeNull();
    expect(card?.textContent).toContain('Hello');
  });

  it('renders the card when only an image is present', () => {
    const { container } = render(LinkPreviewCard, {
      props: { preview: preview({ imageUrl: 'https://example.com/img.png' }) }
    });
    expect(container.querySelector('[data-testid="link-preview-card"]')).not.toBeNull();
  });

  it('shows fog in the reserved image frame, then clears it on failure', async () => {
    const { container } = render(LinkPreviewCard, {
      props: { preview: preview({ imageUrl: 'data:image/png;base64,invalid' }) }
    });
    const card = container.querySelector<HTMLElement>('[data-testid="link-preview-card"]')!;
    const image = card.querySelector<HTMLImageElement>('img')!;
    const height = card.getBoundingClientRect().height;
    expect(height).toBeGreaterThan(0);
    expect(card.querySelector('[data-loading-fog]')).not.toBeNull();

    image.dispatchEvent(new Event('error'));
    expect(image.style.visibility).toBe('hidden');
    await vi.waitFor(() => expect(card.querySelector('[data-loading-fog]')).toBeNull());
    expect(card.getBoundingClientRect().height).toBe(height);
  });

  it('reserves social image heights before load and after an image error', () => {
    const { container } = render(LinkPreviewCard, {
      props: {
        preview: preview({
          socialPost: {
            provider: 'bluesky',
            text: 'Two images',
            author: {
              displayName: 'Alice',
              handle: 'alice',
              avatarUrl: 'data:image/png;base64,badavatar'
            },
            externalLink: {
              url: 'https://example.com/article',
              title: 'Article',
              imageUrl: 'data:image/png;base64,badlink'
            },
            images: [
              { url: 'data:image/png;base64,broken', alt: 'Known size', width: 1200, height: 600 },
              { url: 'data:image/png;base64,invalid', alt: 'Unknown size' }
            ]
          }
        })
      }
    });

    const known = container.querySelector<HTMLImageElement>('img[alt="Known size"]')!;
    const unknown = container.querySelector<HTMLImageElement>('img[alt="Unknown size"]')!;
    const avatar = container.querySelector<HTMLImageElement>(
      'img[src="data:image/png;base64,badavatar"]'
    )!;
    const linkImage = container.querySelector<HTMLImageElement>(
      'img[src="data:image/png;base64,badlink"]'
    )!;
    expect(known.style.aspectRatio).toBe('1200 / 600');
    expect(unknown.style.aspectRatio).toBe('16 / 9');
    const height = known.getBoundingClientRect().height;
    const card = container.querySelector<HTMLElement>('[data-testid="social-post-embed"]')!;
    const cardHeight = card.getBoundingClientRect().height;
    expect(height).toBeGreaterThan(0);

    known.dispatchEvent(new Event('error'));
    expect(known.style.visibility).toBe('hidden');
    expect(known.getBoundingClientRect().height).toBe(height);
    avatar.dispatchEvent(new Event('error'));
    linkImage.dispatchEvent(new Event('error'));
    expect(avatar.style.visibility).toBe('hidden');
    expect(linkImage.style.visibility).toBe('hidden');
    expect(card.getBoundingClientRect().height).toBe(cardHeight);
  });

  it('renders the card when only a description is present', () => {
    const { container } = render(LinkPreviewCard, {
      props: { preview: preview({ description: 'A description' }) }
    });
    expect(container.querySelector('[data-testid="link-preview-card"]')).not.toBeNull();
  });

  it('renders the card when only a site name is present', () => {
    const { container } = render(LinkPreviewCard, {
      props: { preview: preview({ siteName: 'Example' }) }
    });
    expect(container.querySelector('[data-testid="link-preview-card"]')).not.toBeNull();
  });

  it('renders the YouTube embed when embedType is youtube', () => {
    const { container } = render(LinkPreviewCard, {
      props: {
        preview: preview({
          url: 'https://www.youtube.com/watch?v=abc123',
          embedType: 'youtube',
          embedId: 'abc123'
        })
      }
    });
    expect(container.querySelector('[data-testid="link-preview-card"]')).toBeNull();
    expect(container.querySelector('iframe')).not.toBeNull();
  });

  it('upgrades stored generic Vimeo previews and follows URL changes', async () => {
    const { container, rerender } = render(LinkPreviewCard, {
      preview: preview({
        url: 'https://player.vimeo.com/video/76979871?h=abc123def0&autoplay=1',
        title: 'A Vimeo video'
      })
    });
    const player = container.querySelector('iframe')!;
    expect(player).not.toBeNull();
    expect(player.title).toBe('A Vimeo video');
    expect(player.src).toBe('https://player.vimeo.com/video/76979871?h=abc123def0&dnt=1');
    expect(player.loading).toBe('lazy');
    expect(container.querySelector('[data-testid="link-preview-card"]')).toBeNull();

    await rerender({
      preview: preview({ url: 'https://vimeo.com/12345678', title: 'Next video' })
    });
    expect(container.querySelector('iframe')?.src).toBe(
      'https://player.vimeo.com/video/12345678?dnt=1'
    );
    expect(container.querySelector('iframe')?.title).toBe('Next video');

    await rerender({
      preview: preview({ url: 'https://vimeo.com/staff', title: 'Vimeo profile' })
    });
    expect(container.querySelector('iframe')).toBeNull();
    expect(container.querySelector('[data-testid="link-preview-card"]')?.textContent).toContain(
      'Vimeo profile'
    );
  });

  it('dismisses Vimeo from the shared toolbar', () => {
    const onDismiss = vi.fn();
    const { container } = render(LinkPreviewCard, {
      preview: preview({ url: 'https://vimeo.com/76979871' }),
      onDismiss
    });
    container.querySelector<HTMLButtonElement>('[aria-label="Dismiss preview"]')!.click();
    expect(onDismiss).toHaveBeenCalledOnce();
  });

  it('owns context-menu actions for every preview renderer', async () => {
    const open = vi.spyOn(window, 'open').mockImplementation(() => null);
    const sharedProps = {
      canDelete: true,
      serverId: 'remote',
      roomId: 'room-1',
      eventId: 'event-1',
      showDismiss: false
    };
    const { container, rerender } = render(LinkPreviewCard, {
      props: {
        preview: preview({ url: 'https://generic.example', title: 'Generic' }),
        ...sharedProps
      }
    });

    openContextMenu(container, '[data-testid="link-preview-card"]');
    (await menuButton('Open link')).click();
    expect(open).toHaveBeenCalledWith('https://generic.example', '_blank', 'noopener,noreferrer');

    await rerender({
      preview: preview({
        url: 'https://youtube.example/watch?v=abc123',
        embedType: 'youtube',
        embedId: 'abc123'
      }),
      ...sharedProps
    });
    openContextMenu(container, '[data-testid="youtube-embed"]');
    expect((await menuButton('Open on YouTube')).textContent).toContain('Open on YouTube');
    (await menuButton('Delete embed')).click();
    expect(navigation.pushState).toHaveBeenLastCalledWith('', {
      modal: {
        type: 'deleteLinkPreview',
        serverId: 'remote',
        roomId: 'room-1',
        eventId: 'event-1',
        previewUrl: 'https://youtube.example/watch?v=abc123'
      }
    });

    await rerender({
      preview: preview({ url: 'https://vimeo.com/76979871', title: 'Vimeo video' }),
      ...sharedProps
    });
    openContextMenu(container, '[data-testid="vimeo-embed"]');
    (await menuButton('Open link')).click();
    expect(open).toHaveBeenLastCalledWith(
      'https://vimeo.com/76979871',
      '_blank',
      'noopener,noreferrer'
    );
    container.querySelector<HTMLButtonElement>('[aria-label="Delete preview"]')!.click();
    expect(navigation.pushState).toHaveBeenLastCalledWith('', {
      modal: {
        type: 'deleteLinkPreview',
        serverId: 'remote',
        roomId: 'room-1',
        eventId: 'event-1',
        previewUrl: 'https://vimeo.com/76979871'
      }
    });

    await rerender({
      preview: preview({
        url: 'https://social.example/@alice/post',
        socialPost: { provider: 'mastodon', text: 'Hello', images: [] }
      }),
      ...sharedProps
    });
    openContextMenu(container, '[data-testid="social-post-embed"]');
    expect((await menuButton('Open link')).textContent).toContain('Open link');
    (await menuButton('Delete preview')).click();
    expect(navigation.pushState).toHaveBeenLastCalledWith('', {
      modal: {
        type: 'deleteLinkPreview',
        serverId: 'remote',
        roomId: 'room-1',
        eventId: 'event-1',
        previewUrl: 'https://social.example/@alice/post'
      }
    });
  });

  it('routes rich-preview delete controls through the shared owner', async () => {
    const sharedProps = {
      canDelete: true,
      serverId: 'remote',
      roomId: 'room-1',
      eventId: 'event-1',
      showDismiss: false
    };
    const { container, rerender } = render(LinkPreviewCard, {
      props: {
        preview: preview({
          url: 'https://youtube.example/watch?v=abc123',
          embedType: 'youtube',
          embedId: 'abc123'
        }),
        ...sharedProps
      }
    });

    container.querySelector<HTMLButtonElement>('button[aria-label="Delete video"]')?.click();
    expect(navigation.pushState).toHaveBeenLastCalledWith('', {
      modal: {
        type: 'deleteLinkPreview',
        serverId: 'remote',
        roomId: 'room-1',
        eventId: 'event-1',
        previewUrl: 'https://youtube.example/watch?v=abc123'
      }
    });

    await rerender({
      preview: preview({
        url: 'https://social.example/@alice/post',
        socialPost: { provider: 'mastodon', text: 'Hello', images: [] }
      }),
      ...sharedProps
    });
    container.querySelector<HTMLButtonElement>('button[aria-label="Delete preview"]')?.click();
    expect(navigation.pushState).toHaveBeenLastCalledWith('', {
      modal: {
        type: 'deleteLinkPreview',
        serverId: 'remote',
        roomId: 'room-1',
        eventId: 'event-1',
        previewUrl: 'https://social.example/@alice/post'
      }
    });
  });

  it('renders a native social-post snapshot and conceals a warned quote', async () => {
    const { container, rerender } = render(LinkPreviewCard, {
      props: {
        preview: preview({
          url: 'https://bsky.app/profile/bsky.app/post/3kq7aeuwbg42k',
          title: 'Bluesky (@bsky.app)',
          embedType: 'bluesky',
          embedId: 'at://did:plc:z72i7hdynmk6r22z27h6tvur/app.bsky.feed.post/3kq7aeuwbg42k',
          socialPost: {
            provider: 'bluesky',
            author: {
              displayName: 'Bluesky',
              handle: 'bsky.app'
            },
            text: 'A post rendered by Chatto.',
            images: [],
            quotedPost: {
              provider: 'bluesky',
              url: 'https://bsky.app/profile/quoted.example/post/quoted',
              author: {
                displayName: 'Quoted Author',
                handle: 'quoted.example'
              },
              text: 'A quoted post with an attached image.',
              contentWarning: 'Spoilers',
              images: [
                {
                  url: 'https://example.com/quoted.jpg',
                  alt: 'Quoted image'
                }
              ]
            }
          }
        })
      }
    });
    expect(container.querySelector('[data-testid="link-preview-card"]')).toBeNull();
    const card = container.querySelector<HTMLElement>('[data-testid="social-post-embed"]');
    expect(card).not.toBeNull();
    expect(card?.dataset.provider).toBe('bluesky');
    expect(card?.querySelector<HTMLAnchorElement>('a')?.href).toBe(
      'https://bsky.app/profile/bsky.app/post/3kq7aeuwbg42k'
    );
    expect(card?.textContent).toContain('Bluesky');
    expect(card?.textContent).toContain('@bsky.app');
    expect(card?.textContent).toContain('A post rendered by Chatto.');
    expect(card?.querySelector('[data-testid="quoted-social-post"]')).not.toBeNull();
    expect(card?.textContent).not.toContain('A quoted post with an attached image.');
    expect(card?.textContent).toContain('Spoilers');
    expect(card?.querySelector<HTMLImageElement>('img[alt="Quoted image"]')).toBeNull();

    const reveal = Array.from(card?.querySelectorAll('button') ?? []).find((button) =>
      button.textContent?.includes('Show content')
    );
    reveal?.click();
    await vi.waitFor(() => {
      expect(card?.textContent).toContain('A quoted post with an attached image.');
      expect(card?.querySelector<HTMLImageElement>('img[alt="Quoted image"]')).not.toBeNull();
    });
    expect(card?.querySelector('iframe')).toBeNull();

    await rerender({
      preview: preview({
        url: 'https://social.example/@alice/next',
        socialPost: {
          provider: 'mastodon',
          text: 'Outer post',
          images: [],
          quotedPost: {
            provider: 'mastodon',
            url: 'https://remote.example/@bob/next',
            text: 'A different warned quote.',
            contentWarning: 'A different warning',
            images: []
          }
        }
      })
    });
    expect(card?.textContent).toContain('A different warning');
    expect(card?.textContent).not.toContain('A different warned quote.');
  });

  it('conceals a warned social post until the reader reveals it', async () => {
    const { container, rerender } = render(LinkPreviewCard, {
      props: {
        preview: preview({
          url: 'https://social.example/@alice/123',
          socialPost: {
            provider: 'mastodon',
            text: 'Hidden post text',
            contentWarning: 'Sensitive topic',
            images: [{ url: 'https://example.com/hidden.jpg', alt: 'Hidden image' }]
          }
        })
      }
    });

    const card = container.querySelector<HTMLElement>('[data-testid="social-post-embed"]');
    expect(card?.textContent).toContain('Sensitive topic');
    expect(card?.textContent).not.toContain('Hidden post text');
    expect(card?.querySelector<HTMLImageElement>('img[alt="Hidden image"]')).toBeNull();

    const reveal = Array.from(card?.querySelectorAll('button') ?? []).find((button) =>
      button.textContent?.includes('Show content')
    );
    reveal?.click();
    await vi.waitFor(() => {
      expect(card?.textContent).toContain('Hidden post text');
      expect(card?.querySelector<HTMLImageElement>('img[alt="Hidden image"]')).not.toBeNull();
    });

    await rerender({
      preview: preview({
        url: 'https://social.example/@bob/456',
        socialPost: {
          provider: 'mastodon',
          text: 'A different hidden post',
          contentWarning: 'Another sensitive topic',
          images: []
        }
      })
    });
    expect(card?.textContent).toContain('Another sensitive topic');
    expect(card?.textContent).not.toContain('A different hidden post');
  });
});

describe('media previews', () => {
  const gif = {
    url: '/assets/server/public/Aoriginalgif01',
    width: 320,
    height: 240,
    animated: true,
    contentType: 'image/gif',
    videoUrl: null
  };

  it('shows the stored image inline instead of a card', async () => {
    const { container } = render(LinkPreviewCard, {
      preview: preview({ url: 'https://example.com/cat.gif', embedType: 'media', media: gif })
    });

    const frame = container.querySelector('[data-testid="link-preview-media"]');
    expect(frame).not.toBeNull();
    expect(frame?.getAttribute('style')).toContain('--preview-media-ratio: 320 / 240');
    expect(frame?.querySelector('img')?.getAttribute('src')).toBe(gif.url);
    expect(container.querySelector('[data-testid="link-preview-card"]')).toBeNull();
  });

  it('opens the stored media in the file viewer instead of the original link', async () => {
    const screen = render(LinkPreviewCard, {
      preview: preview({
        url: 'https://example.com/media/cat%20dance.gif',
        title: 'Cat dance',
        embedType: 'media',
        media: { ...gif, videoUrl: '/assets/server/public/Aconvertedmp41' }
      })
    });

    await screen.getByRole('button', { name: 'View Cat dance' }).click();
    expect(navigation.pushState).toHaveBeenCalledWith('', {
      modal: {
        type: 'linkMediaViewer',
        url: gif.url,
        videoUrl: '/assets/server/public/Aconvertedmp41',
        filename: 'cat dance.gif',
        contentType: 'image/gif',
        alt: 'Cat dance'
      }
    });
  });

  it('plays the converted MP4 as a muted loop', async () => {
    const { container } = render(LinkPreviewCard, {
      preview: preview({
        url: 'https://example.com/cat.gif',
        embedType: 'media',
        media: { ...gif, videoUrl: '/assets/server/public/Aconvertedmp41' }
      })
    });

    const video = container.querySelector<HTMLVideoElement>('video[data-autoloop]');
    expect(video).not.toBeNull();
    expect(video?.muted).toBe(true);
    expect(video?.loop).toBe(true);
    expect(video?.querySelector('source')?.getAttribute('src')).toBe(
      '/assets/server/public/Aconvertedmp41'
    );
    expect(container.querySelector('img')).toBeNull();
  });

  it('dismisses a media preview in the composer', async () => {
    const onDismiss = vi.fn();
    const screen = render(LinkPreviewCard, {
      preview: preview({ url: 'https://example.com/cat.gif', embedType: 'media', media: gif }),
      onDismiss
    });

    await screen.getByRole('button', { name: 'Dismiss preview' }).click();
    expect(onDismiss).toHaveBeenCalledOnce();
  });
});
