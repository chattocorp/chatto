import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { getToasts, toast } from '$lib/ui/toast';
import { copyToClipboard } from './copyToClipboard';

describe('copyToClipboard', () => {
  const writeText = vi.fn<(value: string) => Promise<void>>();
  const copyFailed = 'Could not copy to clipboard. Select the text and copy it manually.';

  beforeEach(() => {
    toast.clear();
    writeText.mockReset().mockResolvedValue(undefined);
    vi.stubGlobal('navigator', { clipboard: { writeText } });
  });

  afterEach(() => vi.unstubAllGlobals());

  it('starts the write immediately and confirms success after the write completes', async () => {
    const write = Promise.withResolvers<void>();
    writeText.mockReturnValueOnce(write.promise);

    const copied = copyToClipboard('Hello **world**');

    expect(writeText).toHaveBeenCalledWith('Hello **world**');
    expect(getToasts()).toHaveLength(0);

    write.resolve();
    await expect(copied).resolves.toBe(true);
    expect(getToasts()).toMatchObject([{ tone: 'success', message: 'Copied to clipboard' }]);
  });

  it('reports a rejected write with the default failure text', async () => {
    writeText.mockRejectedValueOnce(new Error('denied'));

    await expect(copyToClipboard('Hello')).resolves.toBe(false);

    expect(getToasts()).toMatchObject([{ tone: 'error', message: copyFailed }]);
  });

  it('reports an unavailable clipboard with the default failure text', async () => {
    vi.stubGlobal('navigator', { clipboard: undefined });

    await expect(copyToClipboard('Hello')).resolves.toBe(false);

    expect(writeText).not.toHaveBeenCalled();
    expect(getToasts()).toMatchObject([{ tone: 'error', message: copyFailed }]);
  });

  it('uses custom success and failure text when supplied', async () => {
    const messages = { success: 'Link copied', failure: 'Failed to copy link' };

    await expect(copyToClipboard('https://example.test', messages)).resolves.toBe(true);

    writeText.mockRejectedValueOnce(new Error('denied'));
    await expect(copyToClipboard('https://example.test', messages)).resolves.toBe(false);

    expect(getToasts()).toMatchObject([
      { tone: 'success', message: 'Link copied' },
      { tone: 'error', message: 'Failed to copy link' }
    ]);
  });
});
