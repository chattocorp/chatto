// SPDX-FileCopyrightText: 2026-present Chatto contributors
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import { Code, ConnectError } from '@connectrpc/connect';

/** Retries after the first attempt of one upload request. */
export const maxUploadRetries = 4;

/** Retry transport failures and temporary server pressure, never authorization or validation errors. */
export function isTransientUploadError(error: unknown): boolean {
  const err = ConnectError.from(error);
  return (
    err.code === Code.Unavailable ||
    err.code === Code.DeadlineExceeded ||
    err.code === Code.ResourceExhausted ||
    err.code === Code.Aborted ||
    // The server maps storage failures, including session OCC conflicts, to Internal.
    err.code === Code.Internal ||
    // Connect wraps fetch network failures as Unknown with a TypeError cause.
    (err.code === Code.Unknown && err.cause instanceof TypeError)
  );
}

/** Retry only operations whose session ID is already known. */
export async function retryUploadRequest<T>(request: () => Promise<T>): Promise<T> {
  for (let attempt = 0; ; attempt++) {
    try {
      return await request();
    } catch (err) {
      if (!isTransientUploadError(err) || attempt >= maxUploadRetries) throw err;
      await uploadRetryDelay(attempt);
    }
  }
}

/** Bounded exponential delay with jitter avoids synchronized retries after an outage. */
export async function uploadRetryDelay(attempt: number): Promise<void> {
  const delay = Math.min(8_000, 500 * 2 ** attempt) * (0.5 + Math.random() * 0.5);
  await new Promise<void>((resolve) => setTimeout(resolve, delay));
}
