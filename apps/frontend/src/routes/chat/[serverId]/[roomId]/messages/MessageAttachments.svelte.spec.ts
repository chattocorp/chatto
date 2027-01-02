import '../../../../../app.css';
import { ImageFitMode } from '@chatto/api-types/api/v1/common_pb';
import { tick } from 'svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import MessageAttachments from './MessageAttachments.svelte';
import {
  VideoProcessingStatus,
  type MessageAttachmentView
} from '@chatto/client/timeline/messageAttachments';
import type { RefreshedAttachmentUrls } from '@chatto/client/attachments/attachmentUrls';

const attachmentMocks = vi.hoisted(() => ({
  pushState: vi.fn(),
  refreshAssetUrls: vi.fn(),
  videoPlayerModuleLoaded: vi.fn()
}));

vi.mock('$app/navigation', () => ({
  goto: vi.fn(),
  pushState: attachmentMocks.pushState,
  replaceState: vi.fn()
}));

vi.mock('@chatto/client/api/attachments', async (importActual) => ({
  ...(await importActual<typeof import('@chatto/client/api/attachments')>()),
  createAttachmentAPI: vi.fn(() => ({
    refreshAssetUrls: attachmentMocks.refreshAssetUrls
  }))
}));

vi.mock('$lib/components/chat/VideoPlayer.svelte', async () => {
  attachmentMocks.videoPlayerModuleLoaded();
  return {
    default: (await import('./MessageAttachmentsVideoPlayerStub.svelte')).default
  };
});

vi.mock('$lib/state/servers/scope.svelte', () => ({
  useServerScope: () => ({
    serverId: 'server_1',
    store: {},
    connection: {
      serverId: 'server_1',
      connectBaseUrl: 'https://chat.example.test/api/connect',
      bearerToken: null,
      getAPI: (factory: (config: never) => unknown) => factory({} as never)
    },
    isCurrent: () => true
  })
}));

const transparentGif = 'data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw==';

function emptyRefreshedUrls(): RefreshedAttachmentUrls {
  return {
    assetUrl: null,
    thumbnailAssetUrl: null,
    videoThumbnailAssetUrl: null,
    variantAssetUrls: new Map()
  };
}

function imageAttachment(overrides: Partial<MessageAttachmentView>): MessageAttachmentView {
  return {
    id: 'att_1',
    filename: 'image.jpg',
    contentType: 'image/jpeg',
    width: 800,
    height: 600,
    assetUrl: {
      url: transparentGif,
      expiresAt: '2027-05-29T15:00:00Z'
    },
    thumbnailAssetUrl: {
      url: `${transparentGif}#thumb`,
      expiresAt: '2027-05-29T15:00:00Z'
    },
    videoProcessing: null,
    ...overrides
  };
}

function fileAttachment(overrides: Partial<MessageAttachmentView>): MessageAttachmentView {
  return {
    id: 'file_1',
    filename: 'document.pdf',
    contentType: 'application/pdf',
    width: 0,
    height: 0,
    assetUrl: {
      url: 'https://chat.example.test/document.pdf',
      expiresAt: '2027-05-29T15:00:00Z'
    },
    thumbnailAssetUrl: null,
    videoProcessing: null,
    ...overrides
  };
}

function hlsVideoAttachment(overrides: Partial<MessageAttachmentView> = {}): MessageAttachmentView {
  return {
    id: 'video_1',
    filename: 'clip.mp4',
    contentType: 'video/mp4',
    width: 1280,
    height: 720,
    assetUrl: null,
    thumbnailAssetUrl: null,
    videoProcessing: {
      status: VideoProcessingStatus.Completed,
      durationMs: 12_000,
      width: 1280,
      height: 720,
      thumbnailAssetUrl: null,
      sourceAvailable: true,
      variants: [],
      hlsMasterPlaylistUrl: {
        url: 'https://chat.example.test/assets/hls/video_1/master.m3u8?access=expired',
        expiresAt: '2099-01-01T00:00:00Z'
      },
      reasonCode: null
    },
    ...overrides
  };
}

function renderAttachments(
  attachments: MessageAttachmentView[],
  options: {
    canDeleteAttachment?: boolean;
    canEditAttachmentDescription?: boolean;
    onPlaybackChange?: (active: boolean) => void;
  } = {}
) {
  return render(MessageAttachments, {
    props: {
      attachments,
      serverId: 'server_1',
      roomId: 'room_1',
      eventId: 'event_1',
      ...options
    }
  });
}

async function renderAttachment(
  attachment: MessageAttachmentView,
  options: { canDeleteAttachment?: boolean; canEditAttachmentDescription?: boolean } = {}
) {
  return renderAttachments([attachment], options);
}

function imageFrame(container: HTMLElement, filename: string) {
  const image = container.querySelector<HTMLImageElement>(`img[alt="${filename}"]`);
  expect(image).not.toBeNull();
  const button = image?.closest('button');
  expect(button).not.toBeNull();
  return { image: image!, button: button! };
}

describe('MessageAttachments', () => {
  it('preserves playback across metadata updates and releases it on disposal', async () => {
    const attachment = fileAttachment({ contentType: 'audio/mpeg', filename: 'audio.mp3' });
    const onPlaybackChange = vi.fn();
    const view = await renderAttachments([attachment], { onPlaybackChange });
    const audio = view.container.querySelector('audio')!;
    audio.dispatchEvent(new Event('play'));
    expect(onPlaybackChange.mock.calls).toEqual([[true]]);

    await view.rerender({ attachments: [{ ...attachment, description: 'Updated description' }] });
    expect(view.container.querySelector('audio')).toBe(audio);
    expect(onPlaybackChange.mock.calls).toEqual([[true]]);

    await view.unmount();
    expect(onPlaybackChange.mock.calls).toEqual([[true], [false]]);
    audio.dispatchEvent(new Event('play'));
    expect(onPlaybackChange.mock.calls).toEqual([[true], [false]]);
  });

  beforeEach(() => {
    attachmentMocks.pushState.mockReset();
    attachmentMocks.refreshAssetUrls.mockReset();
    attachmentMocks.videoPlayerModuleLoaded.mockReset();
    attachmentMocks.refreshAssetUrls.mockResolvedValue(new Map());
  });

  it.each([
    'text/html',
    'TEXT/HTML; charset=UTF-8',
    'application/xhtml+xml',
    ' Application/XHTML+XML ; charset=utf-8'
  ])('opens %s in the HTML viewer without fetching the document', async (contentType) => {
    const attachment = fileAttachment({ filename: 'report.html', contentType });
    const view = await renderAttachment(attachment);
    await view.getByRole('button', { name: 'View report.html' }).click();
    expect(attachmentMocks.pushState).toHaveBeenCalledWith('', {
      modal: {
        type: 'attachmentViewer',
        serverId: 'server_1',
        roomId: 'room_1',
        eventId: 'event_1',
        items: [
          expect.objectContaining({ id: attachment.id, filename: attachment.filename, contentType })
        ],
        index: 0
      }
    });
    expect(attachmentMocks.refreshAssetUrls).not.toHaveBeenCalled();
    expect(view.container.querySelector('iframe')).toBeNull();
  });

  it.each(['audio/mpeg'])(
    'pauses only the selected %s before opening its viewer',
    async (contentType) => {
      const attachment = fileAttachment({ filename: 'selected-media', contentType });
      const view = await renderAttachments([
        attachment,
        fileAttachment({ id: 'other', filename: 'other.mp3', contentType: 'audio/mpeg' })
      ]);
      const [selected, other] = view.container.querySelectorAll<HTMLMediaElement>('audio, video');
      const pause = vi.spyOn(selected, 'pause');
      const otherPause = vi.spyOn(other, 'pause');
      await view.getByRole('button', { name: 'View selected-media', exact: true }).click();
      expect(pause).toHaveBeenCalledOnce();
      expect(otherPause).not.toHaveBeenCalled();
      expect(attachmentMocks.pushState).toHaveBeenCalledWith('', {
        modal: expect.objectContaining({
          type: 'attachmentViewer',
          index: 0,
          items: [expect.objectContaining({ id: attachment.id })]
        })
      });
    }
  );

  it.each([fileAttachment({ filename: 'voice.mp3', contentType: 'audio/mpeg' })])(
    'opens $filename through an icon with an accessible filename and tooltip',
    async (attachment) => {
      const view = await renderAttachment(attachment);
      const button = view.getByRole('button', { name: `View ${attachment.filename}`, exact: true });
      await expect.element(button).toHaveAttribute('title', `View ${attachment.filename}`);
      await expect.element(button).toHaveTextContent('');
      expect(view.container.querySelector('bdi')).toBeNull();
      await button.click();
      expect(attachmentMocks.pushState).toHaveBeenCalledWith('', {
        modal: expect.objectContaining({
          type: 'attachmentViewer',
          items: [expect.objectContaining({ id: attachment.id })]
        })
      });
    }
  );

  it.each([
    [false, false],
    [true, false],
    [false, true],
    [true, true]
  ])(
    'keeps audio actions beside or below the player (delete: %s, edit: %s)',
    async (canDeleteAttachment, canEditAttachmentDescription) => {
      const { container } = await renderAttachment(
        fileAttachment({ filename: 'voice.mp3', contentType: 'audio/mpeg' }),
        { canDeleteAttachment, canEditAttachmentDescription }
      );
      const buttons = [...container.querySelectorAll<HTMLButtonElement>('button')];
      expect(buttons.map((button) => button.getAttribute('aria-label'))).toEqual([
        'View voice.mp3',
        ...(canEditAttachmentDescription ? ['Add description'] : []),
        ...(canDeleteAttachment ? ['Delete attachment'] : [])
      ]);
      const audio = container.querySelector('audio')!;
      const frame = audio.closest<HTMLElement>('[data-attachment-media]')!;
      for (const width of [240, 120, 640]) {
        container.style.width = `${width}px`;
        await expect.poll(() => container.scrollWidth).toBeLessThanOrEqual(width);
        const frameBounds = frame.getBoundingClientRect();
        const audioBounds = audio.getBoundingClientRect();
        for (const button of buttons) {
          const bounds = button.getBoundingClientRect();
          expect(button.parentElement!.classList).toContain('preview-actions');
          // The actions end the card's row, or wrap below the player when narrow.
          expect(bounds.left >= audioBounds.right || bounds.top >= audioBounds.bottom).toBe(true);
          expect(bounds.left).toBeGreaterThanOrEqual(frameBounds.left);
          expect(bounds.right).toBeLessThanOrEqual(frameBounds.right);
          expect(bounds.bottom).toBeLessThanOrEqual(frameBounds.bottom);
        }
        if (width === 640) expect(frameBounds.height).toBeLessThanOrEqual(70);
      }
    }
  );

  it('uses equal padding around audio and file card contents', async () => {
    const { container } = await renderAttachments(
      [
        fileAttachment({ id: 'audio', filename: 'voice.mp3', contentType: 'audio/mpeg' }),
        fileAttachment({ id: 'file', filename: 'report.pdf' })
      ],
      { canDeleteAttachment: true, canEditAttachmentDescription: true }
    );
    container.style.width = '640px';
    const cards = [...container.querySelectorAll<HTMLElement>('.attachment-card')];
    expect(cards).toHaveLength(2);
    for (const card of cards) {
      const frame = card.getBoundingClientRect();
      const first = card.firstElementChild!.getBoundingClientRect();
      const actions = card.querySelector('.preview-actions')!.getBoundingClientRect();
      const border = parseFloat(getComputedStyle(card).borderTopWidth);
      expect(first.left - frame.left - border).toBe(12);
      expect(first.top - frame.top - border).toBe(12);
      expect(frame.bottom - first.bottom - border).toBe(12);
      // The content ends before the corner actions start.
      expect(first.right).toBeLessThanOrEqual(actions.left);
      // A card is one row: its actions end the row, centred on it.
      expect(frame.right - actions.right - border).toBe(12);
      expect((actions.top + actions.bottom) / 2).toBeCloseTo((first.top + first.bottom) / 2, 0);
    }
    expect(cards[0].getBoundingClientRect().height).toBe(cards[1].getBoundingClientRect().height);
  });

  it.each(['text/plain', 'application/pdf', 'application/xml'])(
    'opens %s in the shared viewer',
    async (contentType) => {
      const view = await renderAttachment(fileAttachment({ filename: 'report.html', contentType }));
      await view.getByRole('button', { name: 'View report.html' }).click();
      expect(attachmentMocks.pushState).toHaveBeenCalledWith('', {
        modal: expect.objectContaining({
          type: 'attachmentViewer',
          items: [expect.objectContaining({ contentType })],
          index: 0
        })
      });
    }
  );

  it('keeps the video player module out of non-video attachment rendering', async () => {
    await renderAttachment(fileAttachment({}));

    await tick();
    await Promise.resolve();

    expect(attachmentMocks.videoPlayerModuleLoaded).not.toHaveBeenCalled();
  });

  it('renders very tall portrait images as contained narrow strips', async () => {
    const { container } = await renderAttachment(
      imageAttachment({
        filename: 'tall.jpg',
        width: 320,
        height: 1600
      })
    );

    const { image, button } = imageFrame(container, 'tall.jpg');

    expect(button.getAttribute('style')).toContain('width: 40px');
    expect(image.style.aspectRatio).toBe('40 / 200');
    expect(button.getBoundingClientRect().height).toBeLessThanOrEqual(202);
    expect(image.className).toContain('object-contain');
    expect(image.className).not.toContain('object-cover');
    expect(image.className).toContain('h-auto');
    expect(image.className).toContain('w-full');
  });

  it('keeps a narrow portrait image unchanged while fitting its overlay actions', async () => {
    const { container } = await renderAttachment(
      imageAttachment({ filename: 'tall.jpg', width: 320, height: 1600 }),
      { canDeleteAttachment: true, canEditAttachmentDescription: true }
    );
    const { button } = imageFrame(container, 'tall.jpg');
    const wrapper = button.parentElement!.getBoundingClientRect();
    const actions = [...container.querySelectorAll<HTMLElement>('.attachment-action-button')];
    const [first] = actions.map((action) => action.getBoundingClientRect());

    expect(button.getBoundingClientRect().width).toBe(40);
    expect(first.left - wrapper.left).toBeGreaterThanOrEqual(5);
    expect(actions.at(-1)!.getBoundingClientRect().right).toBeLessThanOrEqual(wrapper.right);
    expect(first.top).toBeGreaterThanOrEqual(wrapper.top);
    expect(actions.at(-1)!.getBoundingClientRect().bottom).toBeLessThanOrEqual(wrapper.bottom);
    for (const action of actions) {
      expect(action.getBoundingClientRect().width).toBe(24);
      expect(action.getBoundingClientRect().height).toBe(24);
    }
  });

  it('keeps minimum-width portrait thumbnails at the height limit', async () => {
    const { container } = await renderAttachment(
      imageAttachment({ filename: 'very-tall.jpg', width: 100, height: 2000 })
    );
    const { image, button } = imageFrame(container, 'very-tall.jpg');
    const bounds = button.getBoundingClientRect();

    expect(bounds.width).toBe(24);
    expect(bounds.height).toBe(200);
    expect(image.className).toContain('object-contain');
  });

  it.each([false, true])(
    'overlays image actions without reserving a footer (gallery: %s)',
    async (gallery) => {
      const attachments = [imageAttachment({ id: 'first', filename: 'first.jpg' })];
      if (gallery) attachments.push(imageAttachment({ id: 'second', filename: 'second.jpg' }));
      const { container } = await renderAttachments(attachments, {
        canDeleteAttachment: true,
        canEditAttachmentDescription: true
      });
      const { button } = imageFrame(container, 'first.jpg');
      const image = button.getBoundingClientRect();
      const wrapper = button.parentElement!.getBoundingClientRect();
      const remove = button
        .parentElement!.querySelector<HTMLElement>('[aria-label="Delete attachment"]')!
        .getBoundingClientRect();

      // The rim is the only space around the image.
      expect(wrapper.height - image.height).toBeLessThanOrEqual(10);
      expect(remove.top).toBeGreaterThanOrEqual(image.top);
      expect(remove.bottom).toBeLessThanOrEqual(image.bottom);
      expect(remove.right).toBeLessThanOrEqual(image.right);
    }
  );

  it('renders ultra-wide landscape images as contained shallow strips', async () => {
    const { container } = await renderAttachment(
      imageAttachment({
        filename: 'ultra-wide.jpg',
        width: 2000,
        height: 100
      })
    );

    const { image, button } = imageFrame(container, 'ultra-wide.jpg');

    expect(button.getAttribute('style')).toContain('width: 480px');
    expect(image.style.aspectRatio).toBe('480 / 24');
    expect(image.className).toContain('object-contain');
    expect(image.className).not.toContain('object-cover');
    expect(image.className).toContain('h-auto');
    expect(image.className).toContain('w-full');
  });

  it('keeps ordinary images proportionally sized', async () => {
    const { container } = await renderAttachment(
      imageAttachment({
        filename: 'ordinary.jpg',
        width: 1600,
        height: 900
      })
    );

    const { image, button } = imageFrame(container, 'ordinary.jpg');

    expect(button.getAttribute('style')).toContain('width: 356px');
    expect(image.style.aspectRatio).toBe('356 / 200');
    expect(image.className).toContain('object-cover');
    expect(image.className).toContain('h-auto');
    expect(image.className).toContain('w-full');
  });

  it('keeps a stable fog frame until an image without recorded dimensions loads', async () => {
    const { container } = await renderAttachment(
      imageAttachment({ filename: 'unknown-size.jpg', width: 0, height: 0 })
    );
    const { image, button } = imageFrame(container, 'unknown-size.jpg');

    expect(button.style.width).toBe('320px');
    expect(image.style.aspectRatio).toBe('320 / 200');
    const initialHeight = button.getBoundingClientRect().height;
    expect(initialHeight).toBeGreaterThan(190);
    expect(image.className).toContain('object-contain');
    expect(button.querySelector('[data-loading-fog]')).not.toBeNull();

    image.dispatchEvent(new Event('load'));
    await vi.waitFor(() => expect(button.querySelector('[data-loading-fog]')).toBeNull());
    expect(button.getBoundingClientRect().height).toBe(initialHeight);
  });

  it.each([
    { width: 1600, height: 800, frameWidth: 400 },
    { width: 2000, height: 400, frameWidth: 480 },
    { width: 320, height: 1600, frameWidth: 40 }
  ])('preserves the content ratio inside the image rim ($width × $height)', async (size) => {
    const url = `data:image/svg+xml,${encodeURIComponent(
      `<svg xmlns="http://www.w3.org/2000/svg" width="${size.width}" height="${size.height}"><rect width="100%" height="100%" fill="teal"/></svg>`
    )}`;
    const { container } = await renderAttachment(
      imageAttachment({
        filename: 'ratio.svg',
        width: size.width,
        height: size.height,
        assetUrl: { url, expiresAt: '2099-01-01T00:00:00Z' },
        thumbnailAssetUrl: null
      })
    );
    const { image, button } = imageFrame(container, 'ratio.svg');
    await vi.waitFor(() => expect(image.naturalWidth).toBe(size.width));

    for (const width of [240, 120, 640]) {
      container.style.width = `${width}px`;
      await vi.waitFor(() => {
        const bounds = button.parentElement!.getBoundingClientRect();
        const content = image.getBoundingClientRect();
        expect(bounds.width).toBe(Math.min(width, size.frameWidth + 10));
        expect(content.height).toBeCloseTo((content.width * size.height) / size.width, 1);
        expect(content.left - bounds.left).toBe(5);
        expect(bounds.right - content.right).toBe(5);
        expect(content.top - bounds.top).toBe(5);
        expect(bounds.bottom - content.bottom).toBeCloseTo(5, 1);
        expect(container.scrollWidth).toBe(container.clientWidth);
      });
    }
    expect(container.querySelector('[data-testid="message-image-gallery"]')).toBeNull();
  });

  it.each([
    [1280, 720, 480, 270],
    [1080, 1920, 180, 320],
    [0, 0, 480, 270]
  ])(
    'reserves raw video geometry before metadata and on remount (%sx%s)',
    async (width, height, expectedWidth, expectedHeight) => {
      for (let mount = 0; mount < 2; mount += 1) {
        const view = await renderAttachment(
          fileAttachment({
            filename: 'raw.mp4',
            contentType: 'video/mp4',
            width,
            height
          })
        );
        view.container.style.width = '640px';
        await expect.poll(() => view.container.querySelector('video')).toBeTruthy();
        const frame = view.container.querySelector<HTMLElement>('[data-attachment-media]')!;
        expect(frame.getBoundingClientRect().width).toBeCloseTo(expectedWidth, 0);
        expect(view.container.querySelector('video')!.getBoundingClientRect().height).toBeCloseTo(
          ((expectedWidth - 10) * expectedHeight) / expectedWidth,
          0
        );
        await view.unmount();
      }
    }
  );

  it.each([true, false])(
    'keeps video attachments and long filenames inside the message (processed: %s)',
    async (processed) => {
      const attachment = hlsVideoAttachment();
      attachment.filename =
        'A very long video attachment filename that must not widen the message.mp4';
      if (!processed) {
        attachment.videoProcessing = null;
        attachment.assetUrl = {
          url: 'https://chat.example.test/clip.mp4',
          expiresAt: '2099-01-01T00:00:00Z'
        };
      }
      const { container } = await renderAttachment(attachment);
      await expect
        .poll(() =>
          container.querySelector(
            processed ? '[data-testid="message-attachments-video-player"]' : 'video'
          )
        )
        .toBeTruthy();
      const player = container.querySelector<HTMLElement>(
        processed ? '[data-testid="message-attachments-video-player"]' : 'video'
      )!;
      const wrapper = player.parentElement!;
      for (const width of [240, 120, 640]) {
        container.style.width = `${width}px`;
        await expect.poll(() => wrapper.getBoundingClientRect().width).toBeLessThanOrEqual(width);
        expect(player.getBoundingClientRect().width).toBeLessThanOrEqual(width);
        expect(container.scrollWidth).toBeLessThanOrEqual(width);
      }
    }
  );

  it.each([true, false])(
    'keeps management actions inside narrow video frames (processed: %s)',
    async (processed) => {
      const attachment = processed
        ? hlsVideoAttachment()
        : fileAttachment({ filename: 'raw.mp4', contentType: 'video/mp4' });
      const { container } = await renderAttachment(attachment, {
        canDeleteAttachment: true,
        canEditAttachmentDescription: true
      });
      const playerSelector = processed
        ? '[data-testid="message-attachments-video-player"]'
        : 'video';
      await expect.poll(() => container.querySelector(playerSelector)).toBeTruthy();
      const player = container.querySelector<HTMLElement>(playerSelector)!;
      const edit = container.querySelector<HTMLElement>('[aria-label="Delete attachment"]')!;
      const actions = [...container.querySelectorAll<HTMLElement>('.attachment-action-button')];
      for (const width of [120, 240, 320]) {
        container.style.width = `${width}px`;
        await expect.poll(() => player.getBoundingClientRect().width).toBeLessThanOrEqual(width);
        const bounds = actions.map((action) => action.getBoundingClientRect());
        const frame = player.parentElement!.getBoundingClientRect();
        // The actions float in the top end corner, inside the frame.
        expect(edit.getBoundingClientRect().top).toBeGreaterThanOrEqual(frame.top);
        expect(edit.getBoundingClientRect().bottom).toBeLessThanOrEqual(frame.bottom);
        expect(bounds[0].left).toBeGreaterThanOrEqual(frame.left);
        expect(bounds[bounds.length - 1].right).toBeLessThanOrEqual(frame.right);
        for (const [index, bound] of bounds.entries()) {
          expect(bound.width).toBe(24);
          expect(bound.height).toBe(24);
          expect(bound.top).toBe(bounds[0].top);
          if (index > 0) expect(bound.left - bounds[index - 1].right).toBe(2);
        }
      }
    }
  );

  it.each([
    [3000, 1000, 480, 160],
    [1000, 100, 480, 48],
    [100, 1000, 32, 320]
  ])('does not add a playback canvas to a %sx%s GIF', async (width, height, w, h) => {
    const attachment = hlsVideoAttachment({ filename: 'loop.gif', contentType: 'image/gif' });
    attachment.videoProcessing = { ...attachment.videoProcessing!, width, height };
    const { container } = await renderAttachment(attachment, {
      canDeleteAttachment: true,
      canEditAttachmentDescription: true
    });
    container.style.width = '640px';
    await expect
      .poll(() => container.querySelector('[data-testid="message-attachments-video-player"]'))
      .toBeTruthy();
    const player = container.querySelector<HTMLElement>('.preview-frame')!;
    // A frame with two actions is at least wide enough to hold them.
    expect(player.getBoundingClientRect().width).toBe(Math.max(w, 70));
    const canvas = player
      .querySelector('[data-testid="message-attachments-video-player"]')!
      .getBoundingClientRect();
    expect(canvas.width).toBe(w - 10);
    expect(canvas.height).toBeCloseTo(((w - 10) * h) / w, 0);
    const wrapper = player.parentElement!;
    expect(wrapper.classList.contains('attachment-video-frame')).toBe(false);
    const actions = [...wrapper.querySelectorAll<HTMLElement>('.attachment-action-button')];
    for (const action of actions) {
      expect(action.getBoundingClientRect().left).toBeGreaterThanOrEqual(
        wrapper.getBoundingClientRect().left
      );
    }
  });

  it('uses descriptions as image alt text and sends them to the image viewer', async () => {
    const description = 'A chart with a rising blue line.';
    const { container } = await renderAttachment(imageAttachment({ description }));
    const image = container.querySelector<HTMLImageElement>(`img[alt="${description}"]`)!;

    expect(image).not.toBeNull();
    expect(container.querySelector('button[aria-label="Show description"]')).toBeNull();
    expect(image.closest('button')?.getAttribute('aria-describedby')).toBe(
      'attachment-description-event_1-att_1'
    );
    image.closest('button')!.click();

    await vi.waitFor(() => {
      expect(attachmentMocks.pushState).toHaveBeenCalledWith('', {
        modal: {
          type: 'attachmentViewer',
          serverId: 'server_1',
          roomId: 'room_1',
          eventId: 'event_1',
          items: [expect.objectContaining({ id: 'att_1', filename: 'image.jpg', description })],
          index: 0
        }
      });
    });
  });

  it.each(['ltr', 'rtl'])(
    'keeps the frame size when the corner actions show in %s',
    async (direction) => {
      const { container } = await renderAttachment(
        fileAttachment({ filename: 'raw.mp4', contentType: 'video/mp4' }),
        {
          canDeleteAttachment: true,
          canEditAttachmentDescription: true
        }
      );
      container.dir = direction;
      const actions = container.querySelector<HTMLElement>('.preview-actions')!;
      const frame = actions.parentElement!;
      const before = frame.getBoundingClientRect();
      expect(actions.querySelector('[aria-label="View raw.mp4"]')).toBeNull();
      actions.querySelector<HTMLButtonElement>('button')!.focus();
      expect(frame.getBoundingClientRect().height).toBe(before.height);
      expect(frame.getBoundingClientRect().width).toBe(before.width);
      const bounds = actions.getBoundingClientRect();
      const frameBounds = frame.getBoundingClientRect();
      // The actions follow the text direction to the end corner.
      const border = parseFloat(getComputedStyle(frame).borderTopWidth);
      if (direction === 'rtl') expect(bounds.left - frameBounds.left - border).toBe(8);
      else expect(frameBounds.right - bounds.right - border).toBe(8);
    }
  );

  it('shows management icons directly without opening a menu', async () => {
    const view = await renderAttachment(imageAttachment({ description: 'A chart.' }), {
      canDeleteAttachment: true,
      canEditAttachmentDescription: true
    });
    await expect.element(view.getByRole('button', { name: 'Edit description' })).toBeVisible();
    await expect.element(view.getByRole('button', { name: 'Delete attachment' })).toBeVisible();
    expect(view.container.querySelector('[aria-haspopup="menu"]')).toBeNull();
  });

  it('associates file controls with descriptions and opens the edit dialog', async () => {
    const description = 'Quarterly results in PDF format.';
    const { container } = await renderAttachment(fileAttachment({ description }), {
      canEditAttachmentDescription: true
    });
    const download = container.querySelector<HTMLButtonElement>(
      'button[aria-label^="View document"]'
    )!;

    expect(download.getAttribute('aria-describedby')).toBe('attachment-description-event_1-file_1');
    expect(container.querySelector('button[aria-label="Show description"]')).toBeNull();
    const edit = container.querySelector<HTMLButtonElement>('[aria-label="Edit description"]')!;
    edit.click();

    expect(attachmentMocks.pushState).toHaveBeenCalledWith('', {
      modal: {
        type: 'editAttachmentDescription',
        serverId: 'server_1',
        roomId: 'room_1',
        eventId: 'event_1',
        attachmentId: 'file_1',
        description
      }
    });
  });

  it('uses the same direct management icons for images and ordinary files', async () => {
    const view = await renderAttachments(
      [
        imageAttachment({ filename: 'delete-me.jpg' }),
        fileAttachment({ filename: 'delete-me.pdf' })
      ],
      { canDeleteAttachment: true, canEditAttachmentDescription: true }
    );
    const triggers = view.container.querySelectorAll<HTMLButtonElement>(
      '[aria-label="Delete attachment"]'
    );
    expect(triggers).toHaveLength(2);
    expect(triggers[0].className).toBe(triggers[1].className);
    triggers[1].click();

    expect(attachmentMocks.pushState).toHaveBeenCalledWith('', {
      modal: {
        type: 'deleteAttachment',
        serverId: 'server_1',
        roomId: 'room_1',
        eventId: 'event_1',
        attachmentId: 'file_1'
      }
    });
  });

  it.each(['image/gif', 'image/apng', 'image/png'])(
    'opens the original %s when conversion fails',
    async (contentType) => {
      const attachment = imageAttachment({
        filename: 'animation',
        contentType,
        thumbnailAssetUrl: null,
        videoProcessing: {
          status: VideoProcessingStatus.Failed,
          sourceAvailable: true,
          reasonCode: 'processing_failed',
          variants: []
        }
      });
      const { container } = await renderAttachment(attachment);
      const { image, button } = imageFrame(container, attachment.filename);
      expect(image.src).toBe(attachment.assetUrl?.url);
      button.click();
      expect(attachmentMocks.pushState).toHaveBeenCalledWith('', {
        modal: expect.objectContaining({
          type: 'attachmentViewer',
          items: [expect.objectContaining({ id: attachment.id })]
        })
      });
    }
  );

  it.each([
    ['image/png', false],
    ['video/mp4', true]
  ] as const)(
    'keeps the processing error for %s when no image can be shown',
    async (contentType, sourceAvailable) => {
      const { container } = await renderAttachment(
        fileAttachment({
          contentType,
          videoProcessing: {
            status: VideoProcessingStatus.Failed,
            sourceAvailable,
            reasonCode: sourceAvailable ? 'processing_failed' : 'original_missing',
            variants: []
          }
        })
      );
      await vi.waitFor(() => {
        expect(
          container.querySelector('[data-testid="message-attachments-video-player"]')
        ).not.toBeNull();
      });
    }
  );

  it.each(['image/gif', 'image/apng', 'image/png'])(
    'loops processed %s alongside standard video playback',
    async (contentType) => {
      const animation = hlsVideoAttachment({
        id: 'animation_1',
        filename: `animated.${contentType.split('/')[1]}`,
        contentType,
        videoProcessing: {
          ...hlsVideoAttachment().videoProcessing!,
          hlsMasterPlaylistUrl: null
        }
      });
      const { container } = await renderAttachments([animation, hlsVideoAttachment()]);

      await vi.waitFor(() => {
        expect(
          container.querySelectorAll('[data-testid="message-attachments-video-player"]')
        ).toHaveLength(2);
      });
      const players = container.querySelectorAll<HTMLElement>(
        '[data-testid="message-attachments-video-player"]'
      );
      expect(Array.from(players, (player) => player.dataset.autoLoop)).toEqual(['true', 'false']);
    }
  );

  it.each(['image/gif', 'image/apng', 'image/png'])(
    'opens a processed %s from its canvas without a reader toolbar',
    async (contentType) => {
      const animation = hlsVideoAttachment({
        filename: `animated.${contentType.split('/')[1]}`,
        contentType,
        videoProcessing: {
          ...hlsVideoAttachment().videoProcessing!,
          hlsMasterPlaylistUrl: null,
          variants: [
            {
              quality: '360p',
              width: 640,
              height: 360,
              size: 1024,
              assetUrl: {
                url: 'https://chat.example.test/loop.mp4',
                expiresAt: '2099-01-01T00:00:00Z'
              }
            }
          ]
        }
      });
      const view = await renderAttachment(animation);
      await view.getByTestId('message-attachments-video-player').click();
      expect(view.container.querySelector('.preview-actions')).toBeNull();
      expect(attachmentMocks.pushState).toHaveBeenCalledWith('', {
        modal: expect.objectContaining({
          type: 'attachmentViewer',
          items: [expect.objectContaining({ id: animation.id })],
          index: 0
        })
      });
    }
  );

  it('reserves the image frame while an asset URL is missing', async () => {
    const attachment = imageAttachment({
      filename: 'pending.jpg',
      assetUrl: null,
      thumbnailAssetUrl: null
    });
    const view = await renderAttachment(attachment);
    const { container } = view;
    const button = container.querySelector<HTMLElement>('[data-message-image-attachment]')!;
    const initialHeight = button.getBoundingClientRect().height;

    expect(container.querySelector('img[src=""]')).toBeNull();
    expect(container.querySelector('video[src=""]')).toBeNull();
    expect(container.querySelector('audio[src=""]')).toBeNull();
    expect(container.querySelector('img[alt="pending.jpg"]')).toBeNull();
    await view.rerender({
      attachments: [
        { ...attachment, assetUrl: { url: transparentGif, expiresAt: '2099-01-01T00:00:00Z' } }
      ]
    });
    const { image } = imageFrame(container, 'pending.jpg');
    await vi.waitFor(() => expect(image.complete).toBe(true));
    expect(button.getBoundingClientRect().height).toBe(initialHeight);
  });

  it('refreshes stale attachment URLs when mounted', async () => {
    await renderAttachment(
      imageAttachment({
        assetUrl: {
          url: transparentGif,
          expiresAt: '2026-01-01T00:00:00Z'
        }
      })
    );

    await vi.waitFor(() => {
      expect(attachmentMocks.refreshAssetUrls).toHaveBeenCalledWith('room_1', ['att_1'], {
        width: 960,
        height: 400,
        fit: ImageFitMode.CONTAIN
      });
    });
  });

  it('retries HLS URL recovery after an earlier refresh request fails', async () => {
    attachmentMocks.refreshAssetUrls
      .mockRejectedValueOnce(new Error('network failed'))
      .mockResolvedValueOnce(
        new Map([
          [
            'video_1',
            {
              ...emptyRefreshedUrls(),
              hlsMasterPlaylistUrl: {
                url: 'https://chat.example.test/assets/hls/video_1/master.m3u8?access=fresh',
                expiresAt: '2099-01-02T00:00:00Z'
              }
            }
          ]
        ])
      );
    const { container } = await renderAttachment(hlsVideoAttachment());

    let player: HTMLButtonElement | null = null;
    await vi.waitFor(() => {
      player = container.querySelector<HTMLButtonElement>(
        '[data-testid="message-attachments-video-player"]'
      );
      expect(player).not.toBeNull();
    });

    player!.click();
    await vi.waitFor(() => expect(attachmentMocks.refreshAssetUrls).toHaveBeenCalledTimes(1));
    await new Promise((resolve) => window.setTimeout(resolve, 0));

    player!.click();
    await vi.waitFor(() => expect(attachmentMocks.refreshAssetUrls).toHaveBeenCalledTimes(2));
    await expect.poll(() => player!.dataset.hlsUrl?.includes('access=fresh') ?? false).toBe(true);
  });

  it('clears stale image URLs when refresh returns null asset URLs', async () => {
    attachmentMocks.refreshAssetUrls.mockResolvedValue(new Map([['att_1', emptyRefreshedUrls()]]));
    const { container } = await renderAttachment(
      imageAttachment({
        filename: 'expired.jpg',
        thumbnailAssetUrl: null
      })
    );

    const image = container.querySelector<HTMLImageElement>('img[alt="expired.jpg"]');
    expect(image).not.toBeNull();
    image!.dispatchEvent(new Event('error'));

    await vi.waitFor(() => {
      expect(container.querySelector('img[alt="expired.jpg"]')).toBeNull();
    });
  });

  it('opens the requested image and preserves the complete gallery for the viewer', async () => {
    const view = await renderAttachments([
      imageAttachment({ id: 'first', filename: 'first.jpg' }),
      imageAttachment({ id: 'second', filename: 'second.jpg' }),
      fileAttachment({ id: 'pdf', filename: 'report.pdf' })
    ]);
    await view.getByRole('button', { name: 'View second.jpg' }).click();
    expect(attachmentMocks.pushState).toHaveBeenCalledWith('', {
      modal: {
        type: 'attachmentViewer',
        serverId: 'server_1',
        roomId: 'room_1',
        eventId: 'event_1',
        items: [
          expect.objectContaining({ id: 'first' }),
          expect.objectContaining({ id: 'second' })
        ],
        index: 1
      }
    });
    expect(attachmentMocks.refreshAssetUrls).not.toHaveBeenCalled();
  });

  it('updates gallery fades as its viewport scrolls and resizes', async () => {
    const { container } = await renderAttachments([
      imageAttachment({ id: 'first', width: 1600, height: 900 }),
      imageAttachment({ id: 'second', width: 1600, height: 900 })
    ]);
    const gallery = container.querySelector<HTMLElement>('[data-testid="message-image-gallery"]')!;
    const fades = () =>
      ['start', 'end'].map(
        (edge) =>
          !container
            .querySelector(`[data-testid="message-image-gallery-${edge}-fade"]`)!
            .classList.contains('opacity-0')
      );
    gallery.style.width = '200px';
    await vi.waitFor(() => expect(fades()).toEqual([false, true]));
    gallery.scrollLeft = gallery.scrollWidth;
    await vi.waitFor(() => expect(fades()).toEqual([true, false]));
    gallery.style.width = '1000px';
    await vi.waitFor(() => expect(fades()).toEqual([false, false]));
  });

  it('renders multiple images inside a horizontal gallery with equal-height frames', async () => {
    const { container } = await renderAttachments([
      imageAttachment({
        id: 'wide',
        filename: 'wide.jpg',
        width: 1600,
        height: 900
      }),
      imageAttachment({
        id: 'tall',
        filename: 'tall.jpg',
        width: 320,
        height: 1600
      })
    ]);

    const gallery = container.querySelector<HTMLElement>('[data-testid="message-image-gallery"]');
    expect(gallery).not.toBeNull();
    expect(gallery!.className).toContain('overflow-x-auto');
    expect(gallery!.className).toContain('overscroll-x-contain');
    expect(gallery!.firstElementChild!.className).toContain('gap-3');
    expect(gallery!.firstElementChild!.className).toContain('p-1');
    expect(gallery!.parentElement?.className).toContain('w-full');
    expect(gallery!.parentElement?.getAttribute('style')).toBeNull();
    expect(
      container.querySelector('[data-testid="message-image-gallery-start-fade"]')
    ).not.toBeNull();
    expect(
      container.querySelector('[data-testid="message-image-gallery-end-fade"]')
    ).not.toBeNull();

    const buttons = Array.from(gallery!.querySelectorAll<HTMLButtonElement>('button'));
    expect(buttons).toHaveLength(2);
    expect(buttons.map((button) => button.style.height)).toEqual(['180px', '180px']);
    expect(buttons.every((button) => Number.parseFloat(button.style.width) <= 320)).toBe(true);
  });

  it('fills moderately wide gallery image frames', async () => {
    const { container } = await renderAttachments([
      imageAttachment({
        id: 'moderately-wide',
        filename: 'moderately-wide.jpg',
        width: 1200,
        height: 600
      }),
      imageAttachment({
        id: 'ordinary',
        filename: 'ordinary.jpg',
        width: 800,
        height: 600
      })
    ]);

    const { image, button } = imageFrame(container, 'moderately-wide.jpg');

    expect(button.closest('[data-testid="message-image-gallery"]')).not.toBeNull();
    expect(button.getAttribute('style')).toContain('width: 320px');
    expect(button.getAttribute('style')).toContain('height: 180px');
    expect(image.className).toContain('object-cover');
    expect(image.className).not.toContain('object-contain');
  });

  it('fills moderately tall gallery image frames', async () => {
    const { container } = await renderAttachments([
      imageAttachment({
        id: 'moderately-tall',
        filename: 'moderately-tall.jpg',
        width: 400,
        height: 1000
      }),
      imageAttachment({
        id: 'ordinary',
        filename: 'ordinary.jpg',
        width: 800,
        height: 600
      })
    ]);

    const { image, button } = imageFrame(container, 'moderately-tall.jpg');

    expect(button.closest('[data-testid="message-image-gallery"]')).not.toBeNull();
    expect(button.getAttribute('style')).toContain('width: 72px');
    expect(button.getAttribute('style')).toContain('height: 180px');
    expect(image.className).toContain('object-cover');
    expect(image.className).not.toContain('object-contain');
  });

  it('contains ultra-wide gallery images instead of creating shallow thumbnails', async () => {
    const { container } = await renderAttachments([
      imageAttachment({
        id: 'ultra-wide',
        filename: 'ultra-wide.jpg',
        width: 2000,
        height: 100
      }),
      imageAttachment({
        id: 'ordinary',
        filename: 'ordinary.jpg',
        width: 1600,
        height: 900
      })
    ]);

    const { image, button } = imageFrame(container, 'ultra-wide.jpg');

    expect(button.closest('[data-testid="message-image-gallery"]')).not.toBeNull();
    expect(button.getAttribute('style')).toContain('width: 320px');
    expect(button.getAttribute('style')).toContain('height: 180px');
    expect(image.className).toContain('object-contain');
    expect(image.className).not.toContain('object-cover');
  });

  it('contains ultra-tall gallery images instead of cropping them', async () => {
    const { container } = await renderAttachments([
      imageAttachment({
        id: 'ultra-tall',
        filename: 'ultra-tall.jpg',
        width: 320,
        height: 1600
      }),
      imageAttachment({
        id: 'ordinary',
        filename: 'ordinary.jpg',
        width: 1600,
        height: 900
      })
    ]);

    const { image, button } = imageFrame(container, 'ultra-tall.jpg');

    expect(button.closest('[data-testid="message-image-gallery"]')).not.toBeNull();
    expect(button.getAttribute('style')).toContain('width: 72px');
    expect(button.getAttribute('style')).toContain('height: 180px');
    expect(image.className).toContain('object-contain');
    expect(image.className).not.toContain('object-cover');
  });

  it('renders image galleries before non-image attachments in mixed messages', async () => {
    const { container } = await renderAttachments([
      imageAttachment({
        id: 'first-image',
        filename: 'first.jpg'
      }),
      fileAttachment({
        id: 'document',
        filename: 'document.pdf'
      }),
      imageAttachment({
        id: 'second-image',
        filename: 'second.jpg'
      })
    ]);

    const gallery = container.querySelector<HTMLElement>('[data-testid="message-image-gallery"]');
    const downloadButton = container.querySelector<HTMLButtonElement>(
      'button[aria-label^="View document"]'
    );

    expect(gallery).not.toBeNull();
    expect(gallery!.querySelectorAll('button[aria-label^="View"]')).toHaveLength(2);
    expect(downloadButton).not.toBeNull();
    expect(
      gallery!.compareDocumentPosition(downloadButton!) & Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy();
  });
});
