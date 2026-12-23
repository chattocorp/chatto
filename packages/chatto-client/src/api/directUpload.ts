// SPDX-FileCopyrightText: 2026-present Chatto contributors
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import type { Client } from '@connectrpc/connect';
import type { AssetUploadService } from '@chatto/api-types/api/v1/asset_uploads_connect';
import type { DirectAssetUpload } from '@chatto/api-types/api/v1/asset_uploads_pb';
import { maxUploadRetries, retryUploadRequest, uploadRetryDelay } from './uploadRetry.js';

const maxParallelParts = 4;
/** Parts that finish faster than this permit more parallel parts. */
const fastPartMs = 15_000;
/** A connection that cannot send the first part in this time does better with chunks. */
const firstPartTimeoutMs = 60_000;
const firstPartRetries = 1;
const partTimeoutMs = 5 * 60_000;

/** The client cannot send files to the storage provider. Chunks can still work. */
export class DirectUploadUnavailableError extends Error {
  constructor(cause: unknown) {
    super('direct upload is not available', { cause });
    this.name = 'DirectUploadUnavailableError';
  }
}

/** Storage failure of one part. It never contains the signed URL. */
class PartUploadError extends Error {
  constructor(
    message: string,
    readonly timedOut: boolean,
    options?: ErrorOptions
  ) {
    super(message, options);
    this.name = 'PartUploadError';
  }
}

export type SendFilePartsOptions = {
  file: File;
  onProgress?: (committedBytes: number, totalBytes: number) => void;
};

/**
 * Sends all parts of a file directly to the storage provider. The first part is
 * alone, because it shows whether the provider is reachable. Throws
 * `DirectUploadUnavailableError` if the provider does not accept that part.
 */
export async function sendFileParts(
  client: Client<typeof AssetUploadService>,
  uploadId: string,
  direct: DirectAssetUpload,
  { file, onProgress }: SendFilePartsOptions
): Promise<void> {
  const partSize = Number(direct.partSize);
  if (!(partSize > 0) || direct.partCount !== Math.ceil(file.size / partSize)) {
    throw new Error('upload returned invalid part parameters');
  }
  const stop = new AbortController();
  let committed = 0;
  let parallel = 1;
  onProgress?.(0, file.size);

  async function sendPart(partNumber: number, retries: number, timeoutMs: number) {
    const start = (partNumber - 1) * partSize;
    // A slice has no media type, so the request has no Content-Type header.
    const body = file.slice(start, start + partSize);
    for (let attempt = 0; ; attempt++) {
      stop.signal.throwIfAborted();
      // Each attempt gets a new URL, because the previous one can be expired.
      const { partUrls } = await retryUploadRequest(() =>
        client.createUploadPartUrls(
          { uploadId, partNumbers: [partNumber] },
          { signal: stop.signal }
        )
      );
      const url = partUrls[0]?.url;
      if (!url) throw new Error('upload did not return a part URL');
      const started = performance.now();
      try {
        await putPart(url, body, timeoutMs, stop.signal);
      } catch (err) {
        if (stop.signal.aborted || attempt >= retries) throw err;
        // The first part has a short limit. Do not wait for that time twice.
        if (partNumber === 1 && err instanceof PartUploadError && err.timedOut) throw err;
        await uploadRetryDelay(attempt);
        continue;
      }
      const fast = performance.now() - started < fastPartMs;
      parallel = fast ? Math.min(maxParallelParts, parallel * 2) : Math.max(1, parallel >> 1);
      committed += body.size;
      onProgress?.(committed, file.size);
      return;
    }
  }

  try {
    await sendPart(1, firstPartRetries, firstPartTimeoutMs);
  } catch (err) {
    throw err instanceof PartUploadError ? new DirectUploadUnavailableError(err) : err;
  }

  const active = new Set<Promise<void>>();
  try {
    for (let next = 2; next <= direct.partCount || active.size > 0;) {
      while (next <= direct.partCount && active.size < parallel) {
        const part: Promise<void> = sendPart(next++, maxUploadRetries, partTimeoutMs).finally(() =>
          active.delete(part)
        );
        active.add(part);
      }
      await Promise.race(active);
    }
  } catch (err) {
    stop.abort();
    await Promise.allSettled(active);
    throw err;
  }
}

/** Sends one part. The URL is a secret, so errors must not contain it. */
async function putPart(url: string, body: Blob, timeoutMs: number, stop: AbortSignal) {
  const timeout = new AbortController();
  const timer = setTimeout(() => timeout.abort(), timeoutMs);
  let response: Response;
  try {
    response = await fetch(url, {
      method: 'PUT',
      body,
      credentials: 'omit',
      referrerPolicy: 'no-referrer',
      signal: AbortSignal.any([timeout.signal, stop])
    });
    // Read the empty body, so that the browser can use the connection again.
    await response.arrayBuffer();
  } catch {
    throw new PartUploadError('storage provider is not reachable', timeout.signal.aborted);
  } finally {
    clearTimeout(timer);
  }
  if (!response.ok) {
    throw new PartUploadError(`storage provider rejected a part (${response.status})`, false);
  }
}
