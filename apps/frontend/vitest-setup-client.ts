/// <reference types="@vitest/browser/matchers" />
/// <reference types="@vitest/browser/providers/playwright" />

import '@chatto/client/svelte';
import { afterEach, vi } from 'vitest';
import { queryClient } from '$lib/query/client';

afterEach(() => {
  queryClient.clear();
});

// `vi.waitFor` ignores the `expect.poll` limit in `vite.config.ts` and stops after
// 1 second. Give it the same limit, because modules that load on demand can need
// longer when the full suite runs in parallel. A call can still set its own limit.
const { waitFor } = vi;
vi.waitFor = (callback, options) =>
  waitFor(callback, {
    timeout: 10_000,
    ...(typeof options === 'number' ? { timeout: options } : options)
  });
