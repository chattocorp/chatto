import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { signIn } from './signIn';

vi.mock('@chatto/client/api/server', () => ({
  getPublicServerInfo: (_origin: string, { signal }: { signal: AbortSignal }) =>
    new Promise((_, reject) => signal.addEventListener('abort', () => reject(signal.reason)))
}));

const popup = { closed: false, document: {}, close: vi.fn() };
beforeEach(() => {
  vi.useFakeTimers();
  popup.closed = false;
  vi.stubGlobal('location', { origin: 'http://localhost:1234' });
  vi.stubGlobal('window', { open: () => popup });
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.useRealTimers();
});
it.each(['cancel', 'timeout', 'closed'])('stops popup sign-in on %s', async (reason) => {
  const attempt = signIn();
  const rejected = expect(attempt.result).rejects.toThrow(
    reason === 'timeout' ? /too long/ : /cancelled/
  );
  if (reason === 'cancel') attempt.cancel();
  else if (reason === 'closed') popup.closed = true;
  await vi.advanceTimersByTimeAsync(reason === 'timeout' ? 300000 : 500);
  await rejected;
  expect(vi.getTimerCount()).toBe(0);
});
