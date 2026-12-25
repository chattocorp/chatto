// SPDX-FileCopyrightText: 2026-present Chatto contributors
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import { Code, ConnectError } from '@connectrpc/connect';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { AssetUploadService } from '@chatto/api-types/api/v1/asset_uploads_connect';
import { createAssetUploadAPI } from '../assetUploads.js';
import { fakeServer, mockService } from '../../testing/fakeServer.js';
import { settle } from '../../testing/timers.js';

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

/** Uploads the same file several times at once through one API instance. */
const uploadFiles = (count: number, uploads = api()) =>
  settle(
    Promise.all(
      Array.from({ length: count }, () => uploads.uploadAttachment({ roomId: 'R1', file }))
    )
  );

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
      referrerPolicy: 'no-referrer',
      redirect: 'error'
    });
    expect(init.headers).toBeUndefined();
    expect((init.body as Blob).type).toBe('');
    expect(progress.mock.calls[0]).toEqual([0, 30]);
    expect(progress.mock.lastCall).toEqual([30, 30]);
    const committed = progress.mock.calls.map(([bytes]) => bytes);
    expect(committed).toEqual([...committed].sort((a, b) => a - b));
  });

  it.each([
    { files: 1, partMs: 100, most: 4 },
    { files: 1, partMs: 20_000, most: 1 },
    { files: 3, partMs: 100, most: 4 }
  ])(
    'has at most $most parts in transfer for $files file(s) when a part takes $partMs ms',
    async ({ files, partMs, most }) => {
      let active = 0;
      const seen: number[] = [];
      put.mockImplementation(async () => {
        seen.push(++active);
        await new Promise((resolve) => setTimeout(resolve, partMs));
        active--;
        return ok();
      });
      await uploadFiles(files);
      expect(put).toHaveBeenCalledTimes(8 * files);
      expect(seen.slice(0, 2)).toEqual([1, 1]);
      expect(Math.max(...seen)).toBe(most);
    }
  );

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

  it.each([1, 3])(
    'tries a provider that does not answer only once for %i file(s)',
    async (files) => {
      put.mockImplementation(
        (_url, init) =>
          new Promise((_resolve, reject) =>
            init.signal!.addEventListener('abort', () => reject(new Error('aborted')))
          )
      );
      await uploadFiles(files);
      expect(put).toHaveBeenCalledOnce();
      expect(mocks.completeUpload.mock.calls.map(([request]) => request.uploadId)).toEqual(
        Array(files).fill('chunked')
      );
    }
  );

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
    await uploadFiles(1, uploads);
    await uploadFiles(2, uploads);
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
    await uploadFiles(3);
    expect(put).toHaveBeenCalledTimes(24);
    expect(mocks.uploadChunk).not.toHaveBeenCalled();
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

  it.each([{}, { partUrls: [{ partNumber: 1, url: 'http://s3.test/1' }] }])(
    'does not send a part without an HTTPS URL: %o',
    async (response) => {
      mocks.createUploadPartUrls.mockReturnValue(response);
      await expect(settle(api().uploadAttachment({ roomId: 'R1', file }))).rejects.toThrow(
        'secure part URL'
      );
      expect(put).not.toHaveBeenCalled();
    }
  );
});
