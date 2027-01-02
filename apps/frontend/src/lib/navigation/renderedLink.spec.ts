import { afterEach, expect, it, vi } from 'vitest';
import { openRenderedLink } from './renderedLink';

const { goto, match } = vi.hoisted(() => ({ goto: vi.fn(), match: vi.fn() }));
vi.mock('$app/navigation', () => ({ goto }));
vi.mock('$app/paths', () => ({ match }));
vi.mock('$lib/chatLinks', () => ({ resolveChatRoute: (path: string) => path }));

afterEach(() => {
  vi.unstubAllGlobals();
  vi.resetAllMocks();
});

it('loads the document when a content link points to an unknown route', async () => {
  const assign = vi.fn();
  vi.stubGlobal('window', { location: { assign } });
  const path = '/chat/-/room/thread/m';
  goto.mockRejectedValue(new Error('Missing route'));
  match.mockResolvedValue(null);
  openRenderedLink(path);
  await vi.waitFor(() => expect(assign).toHaveBeenCalledWith(path));
});

it('respects cancelled navigation to a known route', async () => {
  const assign = vi.fn();
  vi.stubGlobal('window', { location: { assign } });
  const path = '/chat/-/rooms';
  goto.mockRejectedValue(new Error('Cancelled'));
  match.mockResolvedValue({ id: '/chat/[serverId]/rooms' });
  openRenderedLink(path);
  await vi.waitFor(() => expect(match).toHaveBeenCalledWith(path));
  expect(assign).not.toHaveBeenCalled();
});
