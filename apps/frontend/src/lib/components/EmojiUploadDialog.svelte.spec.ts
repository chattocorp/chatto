import { beforeAll, expect, it, vi } from 'vitest';
import { page, userEvent } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';
import { createTestServerScope } from '$lib/test-utils/serverScope.svelte';
import { loadLocaleMessages } from '$lib/i18n/messages';
import { CustomEmoji } from '@chatto/api-types/api/v1/custom_emojis_pb';
import { Code, ConnectError } from '@connectrpc/connect';
import { decodeEmojiPreview, emojiCrop } from '$lib/emojiPreview';
import EmojiUploadDialog from './EmojiUploadDialog.svelte';
import ServerEmoji from './ServerEmoji.svelte';

vi.mock(
  '$lib/state/servers/scope.svelte',
  async () => (await import('$lib/test-utils/serverScope.svelte')).serverScopeModule
);
beforeAll(() => loadLocaleMessages('en-GB'));

it('maps zoom and offsets to the source image edges', () => {
  expect(emojiCrop({ width: 301, height: 101 }, 200, 100, 0)).toEqual({
    left: 250,
    top: 0,
    side: 51
  });
  expect(emojiCrop({ width: 1, height: 10 }, 500, 0, 100)).toEqual({ left: 0, top: 9, side: 1 });
});

function image() {
  const bytes = Uint8Array.from(atob('R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw=='), (c) =>
    c.charCodeAt(0)
  );
  return new File([bytes], 'Heart.gif', { type: 'image/gif' });
}

it('shows the shared image error when a selected PNG cannot be decoded', async () => {
  createTestServerScope({});
  await render(EmojiUploadDialog, { onclose: vi.fn() });
  const file = new File(['invalid'], 'broken.png', { type: 'image/png' });
  await userEvent.upload(document.querySelector<HTMLInputElement>('input[type=file]')!, file);
  await expect.element(page.getByText('Please select an image file')).toBeVisible();
  await expect.element(page.getByRole('button', { name: 'Add emoji', exact: true })).toBeDisabled();
});

it('keeps the original GIF through name corrections, cropping and a rate limit', async () => {
  const create = vi
    .fn()
    .mockRejectedValueOnce(
      new ConnectError('limited', Code.ResourceExhausted, { 'retry-after': '6' })
    )
    .mockResolvedValue({});
  createTestServerScope({
    api: { create },
    store: { customEmojis: { resolve: (name: string) => name.toLowerCase() === 'party' } }
  });
  const onclose = vi.fn();
  await render(EmojiUploadDialog, { onclose });
  await userEvent.upload(document.querySelector<HTMLInputElement>('input[type=file]')!, image());
  const name = page.getByRole('textbox');
  await expect.element(name).toHaveValue('Heart');
  const add = page.getByRole('button', { name: 'Add emoji', exact: true });
  await expect.element(add).toBeDisabled();
  await name.fill('PARTY');
  await expect.element(add).toBeDisabled();
  await name.fill('PartyCat');
  await page.getByText('Crop', { exact: true }).click();
  await add.click();
  await expect.element(page.getByText('Try again in 6 s')).toBeVisible();
  await add.click();
  await vi.waitFor(() => expect(onclose).toHaveBeenCalledOnce());
  expect(create).toHaveBeenLastCalledWith('PartyCat', {
    source: {
      image: new Uint8Array(await image().arrayBuffer()),
      filename: 'Heart.gif',
      contentType: 'image/gif'
    },
    crop: { left: 0, top: 0, side: 1 }
  });
});
it('does not rebind a deleted status ID to a new registration or the legacy marker', async () => {
  const row = new CustomEmoji({
    id: 'new',
    display: { name: 'MyCat', imageUrl: '/assets/emoji/new/v1' }
  });
  createTestServerScope({
    store: { customEmojis: { byId: new Map([[row.id, row]]), resolve: () => row } }
  });
  const view = await render(ServerEmoji, { id: 'old', fallback: '💬' });
  expect(view.container.querySelector('img')).toBeNull();
  expect(view.container.textContent?.trim()).toBe('');
});

// Same 4 × 2 red/blue fixtures as TestEmojiOrientedCrop, with EXIF orientation 6.
it.each([
  [
    'image/png',
    'iVBORw0KGgoAAAANSUhEUgAAAAQAAAACCAIAAADwyuo0AAAAGmVYSWZJSSoACAAAAAEAEgEDAAEAAAAGAAAAAAAAALdIESkAAAAnSURBVHicABoA5f8E/wAAAAAAAQD/AAAAAgAAAAAAAAAAAAAAAAMAKoUCBuQpujEAAAAASUVORK5CYII='
  ],
  [
    'image/webp',
    'UklGRngBAABXRUJQVlA4WAoAAAAIAAAAAwAAAQAAVlA4TDgBAAAvA0AAAA1UIKL/4RJAJAEAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAMAAADAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAANj/+Y/UPABFWElGGgAAAElJKgAIAAAAAQASAQMAAQAAAAYAAAAAAAAA'
  ]
])('previews %s in the same orientation as the stored crop', async (type, encoded) => {
  const bytes = Uint8Array.from(atob(encoded), (c) => c.charCodeAt(0));
  const file = new File([bytes], 'PartyCheck', { type });
  const url = URL.createObjectURL(file);
  try {
    const preview = await decodeEmojiPreview(file, url);
    expect(preview).toMatchObject({ width: 2, height: 4, file });
    const crop = emojiCrop(preview!, 100, 0, 100);
    expect(crop).toEqual({ left: 0, top: 2, side: 2 });
    const image = new Image();
    image.src = preview!.src;
    await image.decode();
    const canvas = document.createElement('canvas');
    const ctx = canvas.getContext('2d')!;
    ctx.drawImage(image, 0, 0);
    expect([...ctx.getImageData(crop.left, crop.top, 1, 1).data]).toEqual([0, 0, 255, 255]);
  } finally {
    URL.revokeObjectURL(url);
  }
});
