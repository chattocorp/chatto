// SPDX-FileCopyrightText: 2026-present Chatto contributors
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import { Code, ConnectError } from '@connectrpc/connect';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { AssetUploadService } from '@chatto/api-types/api/v1/asset_uploads_connect';
import { createAssetUploadAPI } from '../assetUploads.js';
import { fakeServer, mockService } from '../../testing/fakeServer.js';

const mocks = mockService(AssetUploadService);
const put = vi.fn<(url: string, init: RequestInit) => Promise<Response>>();
const api = () =>
  createAssetUploadAPI(fakeServer((router) => router.service(AssetUploadService, mocks)));

const content = '0123456789abcdefghijklmnopqrst';
const file = new File([content], 'clip.mp4', { type: 'video/mp4' });
const stored = new Map<number, string>();
const ok = () => new Response(null, { status: 200 });

beforeEach(() => {
  vi.resetAllMocks();
  vi.useFakeTimers();
  stored.clear();
  vi.stubGlobal('fetch', put);
  // Eight parts of four bytes. The last part has two bytes.
  mocks.createUpload.mockImplementation((request) =>
    request.allowDirectUpload
      ? { upload: { uploadId: 'direct', direct: { partSize: 4n, partCount: 8 } } }
      : { upload: { uploadId: 'chunked', maxChunkSize: 1024 } }
  );
  mocks.createUploadPartUrls.mockImplementation((request) => ({
    partUrls: request.partNumbers.map((partNumber) => ({
      partNumber,
      url: `https://s3.test/${partNumber}?signature=secret-${mocks.createUploadPartUrls.mock.calls.length}`
    }))
  }));
  mocks.uploadChunk.mockImplementation((request) => ({
    upload: { committedOffset: request.offset + BigInt(request.content.length) }
  }));
  mocks.completeUpload.mockReturnValue({ asset: { id: 'asset-1', filename: 'clip.mp4' } });
  mocks.cancelUpload.mockReturnValue({});
  put.mockImplementation(async (url, init) => {
    stored.set(partOf(url), await (init.body as Blob).text());
    return ok();
  });
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const partOf = (url: string) => Number(new URL(url).pathname.slice(1));
const storedContent = () =>
  [...stored]
    .sort(([a], [b]) => a - b)
    .map(([, text]) => text)
    .join('');

async function settle<T>(promise: Promise<T>): Promise<T> {
  const result = Promise.allSettled([promise]);
  await vi.runAllTimersAsync();
  const [outcome] = await result;
  if (outcome.status === 'rejected') throw outcome.reason;
  return outcome.value;
}

describe('direct uploads', () => {
  it('sends every byte in parts without credentials and reports progress', async () => {
    const progress = vi.fn();
    const asset = await settle(
      api().uploadAttachment({ roomId: 'R1', file, onProgress: progress })
    );
    expect(asset.assetId).toBe('asset-1');
    expect(storedContent()).toBe(content);
    expect(mocks.uploadChunk).not.toHaveBeenCalled();
    const init = put.mock.calls[0][1];
    expect(init).toMatchObject({
      method: 'PUT',
      credentials: 'omit',
      referrerPolicy: 'no-referrer'
    });
    expect(init.headers).toBeUndefined();
    expect((init.body as Blob).type).toBe('');
    expect(progress.mock.calls[0]).toEqual([0, 30]);
    expect(progress.mock.lastCall).toEqual([30, 30]);
    const committed = progress.mock.calls.map(([bytes]) => bytes);
    expect(committed).toEqual([...committed].sort((a, b) => a - b));
  });

  it.each([
    { partMs: 100, most: 4 },
    { partMs: 20_000, most: 1 }
  ])('has at most $most parts in transfer when a part takes $partMs ms', async (test) => {
    let active = 0;
    const seen: number[] = [];
    put.mockImplementation(async () => {
      seen.push(++active);
      await new Promise((resolve) => setTimeout(resolve, test.partMs));
      active--;
      return ok();
    });
    await settle(api().uploadAttachment({ roomId: 'R1', file }));
    expect(put).toHaveBeenCalledTimes(8);
    expect(seen.slice(0, 2)).toEqual([1, 1]);
    expect(Math.max(...seen)).toBe(test.most);
  });

  it.each([
    ['a network error', () => Promise.reject(new TypeError('Failed to fetch')), 2],
    ['a rejection', async () => new Response(null, { status: 403 }), 2]
  ] as const)(
    'uses chunks from then on after %s of the first part',
    async (_, answer, attempts) => {
      put.mockImplementation(answer);
      const uploads = api();
      await settle(uploads.uploadAttachment({ roomId: 'R1', file }));
      expect(put).toHaveBeenCalledTimes(attempts);
      expect(mocks.cancelUpload.mock.calls[0][0].uploadId).toBe('direct');
      expect(mocks.completeUpload.mock.calls.map(([request]) => request.uploadId)).toEqual([
        'chunked'
      ]);

      await settle(uploads.uploadAttachment({ roomId: 'R1', file }));
      expect(mocks.createUpload.mock.calls.map(([request]) => request.allowDirectUpload)).toEqual([
        true,
        false,
        false
      ]);
      expect(put).toHaveBeenCalledTimes(attempts);
    }
  );

  it('uses chunks if the first part is too slow, without a second attempt', async () => {
    put.mockImplementation(
      (_url, init) =>
        new Promise((_resolve, reject) =>
          init.signal!.addEventListener('abort', () => reject(new Error('aborted')))
        )
    );
    await settle(api().uploadAttachment({ roomId: 'R1', file }));
    expect(put).toHaveBeenCalledOnce();
    expect(mocks.uploadChunk).toHaveBeenCalled();
  });

  it('limits parts over all files that upload together', async () => {
    let active = 0;
    const seen: number[] = [];
    put.mockImplementation(async () => {
      seen.push(++active);
      await new Promise((resolve) => setTimeout(resolve, 100));
      active--;
      return ok();
    });
    const uploads = api();
    await settle(
      Promise.all([1, 2, 3].map(() => uploads.uploadAttachment({ roomId: 'R1', file })))
    );
    expect(put).toHaveBeenCalledTimes(24);
    expect(seen.slice(0, 2)).toEqual([1, 1]);
    expect(Math.max(...seen)).toBe(4);
  });

  it('does not send more parts at once because a short last part was fast', async () => {
    let active = 0;
    let most = 0;
    put.mockImplementation(async (_url, init) => {
      most = Math.max(most, ++active);
      const full = (init.body as Blob).size === 4;
      await new Promise((resolve) => setTimeout(resolve, full ? 20_000 : 5_000));
      active--;
      return ok();
    });
    const uploads = api();
    await settle(uploads.uploadAttachment({ roomId: 'R1', file }));
    await settle(Promise.all([1, 2].map(() => uploads.uploadAttachment({ roomId: 'R1', file }))));
    expect(most).toBe(1);
  });

  it('does not count the wait for a slot as a slow first part', async () => {
    // Each part takes 40 seconds, so the third first part starts after 80 seconds.
    put.mockImplementation(async (_url, init) => {
      await new Promise((resolve, reject) => {
        setTimeout(resolve, 40_000);
        init.signal!.addEventListener('abort', () => reject(new Error('aborted')));
      });
      return ok();
    });
    const uploads = api();
    await settle(
      Promise.all([1, 2, 3].map(() => uploads.uploadAttachment({ roomId: 'R1', file })))
    );
    expect(put).toHaveBeenCalledTimes(24);
    expect(mocks.uploadChunk).not.toHaveBeenCalled();
  });

  it('does not try the provider again for files that wait after it was unreachable', async () => {
    put.mockImplementation(
      (_url, init) =>
        new Promise((_resolve, reject) =>
          init.signal!.addEventListener('abort', () => reject(new Error('aborted')))
        )
    );
    const uploads = api();
    await settle(
      Promise.all([1, 2, 3].map(() => uploads.uploadAttachment({ roomId: 'R1', file })))
    );
    expect(put).toHaveBeenCalledOnce();
    expect(mocks.completeUpload.mock.calls.map(([request]) => request.uploadId)).toEqual([
      'chunked',
      'chunked',
      'chunked'
    ]);
  });

  it('gets a part URL again when the first request does not answer', async () => {
    mocks.createUploadPartUrls.mockImplementationOnce(async (_request, context) => {
      await new Promise<void>((resolve) =>
        context.signal.addEventListener('abort', () => resolve(), { once: true })
      );
      throw new ConnectError('request ended', Code.Canceled);
    });
    await settle(api().uploadAttachment({ roomId: 'R1', file }));
    expect(storedContent()).toBe(content);
    expect(mocks.uploadChunk).not.toHaveBeenCalled();
  });

  it('requests a new URL for a later part that fails', async () => {
    let failed = false;
    put.mockImplementation(async (url, init) => {
      if (partOf(url) === 3 && !failed) {
        failed = true;
        return new Response(null, { status: 403 });
      }
      stored.set(partOf(url), await (init.body as Blob).text());
      return ok();
    });
    await settle(api().uploadAttachment({ roomId: 'R1', file }));
    expect(storedContent()).toBe(content);
    const urls = put.mock.calls.map(([url]) => url).filter((url) => partOf(url) === 3);
    expect(new Set(urls).size).toBe(2);
  });

  it('fails and stops the other parts if a later part keeps failing', async () => {
    put.mockImplementation(async (url) => {
      if (partOf(url) === 3) throw new TypeError(`cannot fetch ${url}`);
      return ok();
    });
    const uploads = api();
    const error = await settle(uploads.uploadAttachment({ roomId: 'R1', file })).catch(
      (err: unknown) => err as Error
    );
    expect(String(error)).toContain('not reachable');
    expect(JSON.stringify([error, String((error as Error).cause)])).not.toContain('secret');
    expect(put.mock.calls.filter(([url]) => partOf(url) === 3)).toHaveLength(5);
    expect(mocks.cancelUpload).toHaveBeenCalledOnce();
    expect(mocks.uploadChunk).not.toHaveBeenCalled();
    expect(mocks.completeUpload).not.toHaveBeenCalled();
  });

  it('does not change the route when the server denies a part URL', async () => {
    mocks.createUploadPartUrls.mockRejectedValue(new ConnectError('denied', Code.PermissionDenied));
    await expect(settle(api().uploadAttachment({ roomId: 'R1', file }))).rejects.toThrow('denied');
    expect(put).not.toHaveBeenCalled();
    expect(mocks.createUpload).toHaveBeenCalledOnce();
  });

  it.each([
    { partSize: 0n, partCount: 8 },
    { partSize: 4n, partCount: 7 }
  ])('rejects invalid part parameters %o', async (direct) => {
    mocks.createUpload.mockReturnValue({ upload: { uploadId: 'direct', direct } });
    await expect(settle(api().uploadAttachment({ roomId: 'R1', file }))).rejects.toThrow(
      'invalid part parameters'
    );
    expect(put).not.toHaveBeenCalled();
  });

  it('fails if the server returns no part URL', async () => {
    mocks.createUploadPartUrls.mockReturnValue({});
    await expect(settle(api().uploadAttachment({ roomId: 'R1', file }))).rejects.toThrow(
      'part URL'
    );
  });
});
