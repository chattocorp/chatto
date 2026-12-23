import { sha256 } from 'js-sha256';
import { Code, ConnectError } from '@connectrpc/connect';
import { AssetUploadService } from '@chatto/api-types/api/v1/asset_uploads_connect';
import { createChattoClient, skipNetworkRetry, type ConnectAPIConfig } from './connect.js';
import { DirectUploadRoute, DirectUploadUnavailableError, sendFileParts } from './directUpload.js';
import {
  isTransientUploadError,
  maxUploadRetries,
  retryUploadRequest,
  uploadRetryDelay
} from './uploadRetry.js';

export type UploadedAsset = {
  assetId: string;
  filename: string;
  contentType: string;
  size: bigint;
  width: number;
  height: number;
};

export type UploadAttachmentOptions = {
  roomId: string;
  file: File;
  onProgress?: (committedBytes: number, totalBytes: number) => void;
};

const fallbackChunkSize = 512 * 1024;
const initialChunkSize = 256 * 1024;
const minimumChunkSize = 64 * 1024;
const targetChunkDurationMs = 15_000;
const chunkTimeoutMs = 60_000;
/** The fallback to chunks waits for a cancellation, so the limit is short. */
const cancelTimeoutMs = 5_000;

/**
 * Uploads attachments on the route that the server selects: in parts directly
 * to its storage provider, or in sequential, checksummed chunks. If the storage
 * provider is not reachable, this API uses chunks from then on (ADR-138). Keep
 * one instance for each connection, so that later uploads skip the failure.
 */
export function createAssetUploadAPI(config: ConnectAPIConfig) {
  const client = createChattoClient(AssetUploadService, config);
  const direct = new DirectUploadRoute();

  async function createUpload(options: UploadAttachmentOptions, fullHash: string) {
    const created = await client.createUpload({
      roomId: options.roomId,
      filename: options.file.name || 'attachment',
      contentType: options.file.type || 'application/octet-stream',
      size: BigInt(options.file.size),
      sha256: fullHash,
      allowDirectUpload: direct.available
    });
    const upload = created.upload;
    if (!upload?.uploadId) {
      throw new Error('upload did not return an upload id');
    }
    return upload;
  }

  async function completeUpload(uploadId: string): Promise<UploadedAsset> {
    // Completion returns the same asset when its previous response was lost.
    const completed = await retryUploadRequest(() => client.completeUpload({ uploadId }));
    if (!completed.asset?.id) {
      throw new Error('completed upload did not return an asset id');
    }
    return {
      assetId: completed.asset.id,
      filename: completed.asset.filename,
      contentType: completed.asset.contentType,
      size: completed.asset.size,
      width: completed.asset.width,
      height: completed.asset.height
    };
  }

  /** Release server storage early. The server also removes expired uploads. */
  async function cancelUpload(uploadId: string) {
    await client.cancelUpload({ uploadId }, { timeoutMs: cancelTimeoutMs }).catch(() => undefined);
  }

  return {
    async uploadAttachment(options: UploadAttachmentOptions): Promise<UploadedAsset> {
      const fullHash = await fileSHA256(options.file);
      let upload = await createUpload(options, fullHash);
      if (upload.direct) {
        try {
          await sendFileParts(client, direct, upload.uploadId, upload.direct, options);
          return await completeUpload(upload.uploadId);
        } catch (err) {
          await cancelUpload(upload.uploadId);
          if (!(err instanceof DirectUploadUnavailableError)) throw err;
          upload = await createUpload(options, fullHash);
        }
      }

      let offset = checkedOffset(upload.committedOffset, 0, options.file.size);
      const maximum = Math.max(1, upload.maxChunkSize || fallbackChunkSize);
      const minimum = Math.min(minimumChunkSize, maximum);
      let chunkSize = Math.min(initialChunkSize, maximum);
      options.onProgress?.(offset, options.file.size);

      let chunkRetryCount = 0;
      while (offset < options.file.size) {
        const end = Math.min(offset + chunkSize, options.file.size);
        const chunk = new Uint8Array(await options.file.slice(offset, end).arrayBuffer());
        const chunkSha256 = sha256(chunk);
        const started = performance.now();
        try {
          const response = await client.uploadChunk(
            { uploadId: upload.uploadId, offset: BigInt(offset), content: chunk, chunkSha256 },
            { timeoutMs: chunkTimeoutMs }
          );
          offset = checkedOffset(response.upload?.committedOffset, end, end);
          // Include server/queue latency: this is a conservative throughput
          // estimate. Limit growth so one fast sample cannot cause a large jump.
          const duration = Math.max(1, performance.now() - started);
          chunkSize = Math.max(
            minimum,
            Math.min(
              maximum,
              chunkSize * 2,
              Math.floor((chunk.length * targetChunkDurationMs) / duration)
            )
          );
        } catch (err) {
          // An offset conflict can mean a timed-out attempt committed late.
          // Check it, but do not retry other permanent errors or auth loss.
          if (
            !isTransientUploadError(err) &&
            ConnectError.from(err).code !== Code.InvalidArgument
          ) {
            throw err;
          }
          const resumed = await retryUploadRequest(() =>
            client.getUpload(
              { uploadId: upload.uploadId },
              // `retryUploadRequest` repeats this read with its own limit.
              { timeoutMs: chunkTimeoutMs, ...skipNetworkRetry() }
            )
          );
          const resumedOffset = checkedOffset(
            resumed.upload?.committedOffset,
            offset,
            options.file.size
          );
          if (ConnectError.from(err).code === Code.DeadlineExceeded) {
            // A full deadline is four target intervals. Reduce aggressively
            // enough to recover from a bandwidth drop within the retry budget.
            chunkSize = Math.max(
              minimum,
              Math.floor((chunk.length * targetChunkDurationMs) / chunkTimeoutMs)
            );
          }
          if (resumedOffset > offset) {
            offset = resumedOffset;
            chunkRetryCount = 0;
            options.onProgress?.(offset, options.file.size);
            continue;
          }
          if (!isTransientUploadError(err) || chunkRetryCount >= maxUploadRetries) throw err;
          await uploadRetryDelay(chunkRetryCount++);
          continue;
        }
        chunkRetryCount = 0;
        options.onProgress?.(offset, options.file.size);
      }

      return completeUpload(upload.uploadId);
    }
  };
}

/** Reject missing, regressing, or out-of-file offsets instead of skipping bytes or looping. */
function checkedOffset(value: bigint | undefined, minimum: number, maximum: number): number {
  if (value === undefined || value < BigInt(minimum) || value > BigInt(maximum)) {
    throw new Error('upload returned an invalid committed offset');
  }
  return Number(value);
}

async function fileSHA256(file: File): Promise<string> {
  const hash = sha256.create();
  const reader = file.stream().getReader();
  try {
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      hash.update(value);
    }
  } finally {
    reader.releaseLock();
  }
  return hash.hex();
}
