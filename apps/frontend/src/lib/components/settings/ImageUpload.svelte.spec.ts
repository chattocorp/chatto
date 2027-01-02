import '../../../app.css';
import { createRawSnippet, flushSync } from 'svelte';
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { loadLocaleMessages } from '$lib/i18n/messages';
import { toast } from '$lib/ui/toast';
import ImageUpload from './ImageUpload.svelte';

const image = new File(['image'], 'photo.png', { type: 'image/png' });
const text = new File(['text'], 'notes.txt', { type: 'text/plain' });
const largeImage = new File([new Uint8Array(10 * 1024 * 1024 + 1)], 'large.png', {
  type: 'image/png'
});

async function renderUpload(
  options: { subject?: string; hasImage?: boolean; pending?: 'upload' | 'delete' } = {}
) {
  const onupload = vi.fn();
  const ondelete = vi.fn();
  const { container } = await render(ImageUpload, {
    props: {
      title: 'Logo',
      description: 'Upload a logo.',
      dropSubtitle: 'Upload as logo',
      uploadLabel: 'Upload logo',
      hasImage: false,
      testid: 'upload',
      preview: createRawSnippet(() => ({ render: () => '<span>Preview</span>' })),
      onupload,
      ondelete,
      ...options
    }
  });
  const area = container.querySelector<HTMLElement>('[data-testid="upload"]')!;
  return { area, buttons: [...area.querySelectorAll('button')], onupload, ondelete };
}

function transferOf(file: File): DataTransfer {
  const transfer = new DataTransfer();
  transfer.items.add(file);
  return transfer;
}

function pick(area: HTMLElement, file: File): HTMLInputElement {
  const input = area.querySelector<HTMLInputElement>('input[type="file"]')!;
  input.files = transferOf(file).files;
  input.dispatchEvent(new Event('change', { bubbles: true }));
  return input;
}

function drag(area: HTMLElement, type: 'dragenter' | 'drop', file: File): void {
  area.dispatchEvent(
    new DragEvent(type, { bubbles: true, cancelable: true, dataTransfer: transferOf(file) })
  );
  flushSync();
}

describe('ImageUpload', () => {
  beforeAll(() => loadLocaleMessages('en-GB'));
  beforeEach(() => {
    vi.restoreAllMocks();
    vi.spyOn(toast, 'error');
  });

  it('passes on a selected image and clears the input for the next selection', async () => {
    const { area, onupload } = await renderUpload();
    const input = pick(area, image);
    expect(onupload).toHaveBeenCalledExactlyOnceWith(image);
    expect(input.value).toBe('');
  });

  it('passes on a dropped image and shows the drop target only during the drag', async () => {
    const { area, onupload } = await renderUpload();
    drag(area, 'dragenter', image);
    expect(area.textContent).toContain('Upload as logo');
    drag(area, 'drop', image);
    expect(area.textContent).not.toContain('Upload as logo');
    expect(onupload).toHaveBeenCalledExactlyOnceWith(image);
  });

  it.each([
    ['a file that is not an image', text, 'Please select an image file'],
    ['an image that is too large', largeImage, 'Image must be less than 10MB']
  ])('rejects %s', async (_name, file, message) => {
    const { area, onupload } = await renderUpload();
    pick(area, file);
    expect(onupload).not.toHaveBeenCalled();
    expect(toast.error).toHaveBeenCalledExactlyOnceWith(message);
  });

  it('offers the removal only for an existing image', async () => {
    expect((await renderUpload()).buttons).toHaveLength(1);
    const { buttons, ondelete } = await renderUpload({ hasImage: true });
    buttons[1].click();
    expect(ondelete).toHaveBeenCalledOnce();
  });

  it.each(['upload', 'delete'] as const)('blocks both actions during an %s', async (pending) => {
    const { area, buttons, onupload } = await renderUpload({ hasImage: true, pending });
    expect(buttons.map((button) => button.disabled)).toEqual([true, true]);
    pick(area, image);
    expect(onupload).not.toHaveBeenCalled();
  });

  it('names whose image the actions change', async () => {
    const { area, buttons } = await renderUpload({ hasImage: true, subject: 'Alice' });
    expect(area.getAttribute('aria-label')).toBe('Logo: Alice');
    expect(buttons.map((button) => button.getAttribute('aria-label'))).toEqual([
      'Upload logo: Alice',
      'Remove: Alice'
    ]);
  });
});
