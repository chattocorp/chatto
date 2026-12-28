// SPDX-FileCopyrightText: 2026-present Chatto contributors
//
// SPDX-License-Identifier: AGPL-3.0-or-later

import { vi } from 'vitest';

/** Drive retry timers while preserving rejection handling before timers run. */
export async function settle<T>(promise: Promise<T>): Promise<T> {
  const result = Promise.allSettled([promise]);
  await vi.runAllTimersAsync();
  const [outcome] = await result;
  if (outcome.status === 'rejected') throw outcome.reason;
  return outcome.value;
}
