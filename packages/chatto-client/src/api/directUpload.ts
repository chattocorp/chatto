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
const partUrlTimeoutMs = 60_000;

/** The client cannot send files to the storage provider. Chunks can still work. */
export class DirectUploadUnavailableError extends Error {
  constructor(cause?: unknown) {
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
 * State of direct uploads that all files of one connection share. Files that
 * upload together thus have at most four parts in transfer, not four each. The
 * limit starts at one, so the first part shows alone whether the storage
 * provider is reachable and how fast the connection is.
 */
export class DirectUploadRoute {
  /** False after the provider did not accept the first part of a file. */
  available = true;
  #limit = 1;
  #active = 0;
  #waiting: (() => void)[] = [];

  /**
   * Runs one part transfer when a slot is free and adjusts the limit to its
   * duration. A short last part says little about the speed of the connection,
   * so only a full part can raise the limit.
   */
  async run(fullPart: boolean, transfer: () => Promise<void>): Promise<void> {
    while (this.#active >= this.#limit) {
      await new Promise<void>((resolve) => this.#waiting.push(resolve));
    }
    this.#active++;
    try {
      const started = performance.now();
      await transfer();
      if (performance.now() - started >= fastPartMs) {
        this.#limit = Math.max(1, this.#limit >> 1);
      } else if (fullPart) {
        this.#limit = Math.min(maxParallelParts, this.#limit * 2);
      }
    } finally {
      this.#active--;
      // Each waiting transfer checks the limit again.
      for (const resolve of this.#waiting.splice(0)) resolve();
    }
  }
}

/**
 * Sends all parts of a file directly to the storage provider. Throws
 * `DirectUploadUnavailableError` if the provider does not accept the first part.
 */
export async function sendFileParts(
  client: Client<typeof AssetUploadService>,
  route: DirectUploadRoute,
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
  onProgress?.(0, file.size);

  /** Each attempt gets a new URL, because the previous one can be expired. */
  async function transferPart(partNumber: number, body: Blob, timeoutMs: number) {
    stop.signal.throwIfAborted();
    const { partUrls } = await retryUploadRequest(() =>
      client.createUploadPartUrls(
        { uploadId, partNumbers: [partNumber] },
        { signal: stop.signal, timeoutMs: partUrlTimeoutMs }
      )
    );
    const url = partUrls[0]?.url;
    if (!url?.startsWith('https://')) throw new Error('upload did not return a secure part URL');
    await putPart(url, body, timeoutMs, stop.signal);
  }

  async function sendPart(partNumber: number) {
    const first = partNumber === 1;
    const retries = first ? firstPartRetries : maxUploadRetries;
    const start = (partNumber - 1) * partSize;
    // A slice has no media type, so the request has no Content-Type header.
    const body = file.slice(start, start + partSize);
    for (let attempt = 0; ; attempt++) {
      try {
        await route.run(body.size === partSize, async () => {
          if (first && !route.available) throw new DirectUploadUnavailableError();
          try {
            await transferPart(partNumber, body, first ? firstPartTimeoutMs : partTimeoutMs);
          } catch (err) {
            // The first part has a short limit. Do not wait for that time twice.
            if (first && err instanceof PartUploadError && (err.timedOut || attempt >= retries)) {
              // Set this before another file gets the slot.
              route.available = false;
              throw new DirectUploadUnavailableError(err);
            }
            throw err;
          }
        });
        break;
      } catch (err) {
        if (stop.signal.aborted || !(err instanceof PartUploadError) || attempt >= retries) {
          throw err;
        }
        await uploadRetryDelay(attempt);
      }
    }
    committed += body.size;
    onProgress?.(committed, file.size);
  }

  await sendPart(1);
  let next = 2;
  const workers = Array.from({ length: maxParallelParts }, async () => {
    while (next <= direct.partCount && !stop.signal.aborted) await sendPart(next++);
  });
  try {
    await Promise.all(workers);
  } catch (err) {
    stop.abort();
    await Promise.allSettled(workers);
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
      redirect: 'error',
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
