import { afterEach, describe, expect, it, vi } from 'vitest';
import { postAuthRequest } from './authRequest';

afterEach(() => vi.unstubAllGlobals());

function respond(response: Response) {
  const fetcher = vi.fn(async () => response);
  vi.stubGlobal('fetch', fetcher);
  return fetcher;
}

describe('postAuthRequest', () => {
  it('posts JSON with the extra headers and returns the response', async () => {
    const fetcher = respond(Response.json({ ok: true }));

    const response = await postAuthRequest('/auth/example', { a: 1 }, 'Failed', { 'X-Mode': 'm' });

    expect(await response.json()).toEqual({ ok: true });
    expect(fetcher).toHaveBeenCalledWith('/auth/example', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Mode': 'm' },
      body: '{"a":1}',
      credentials: 'include'
    });
  });

  it('throws the server message', async () => {
    respond(Response.json({ error: 'Link expired' }, { status: 400 }));
    await expect(postAuthRequest('/auth/example', {}, 'Failed')).rejects.toThrow('Link expired');
  });

  it('throws the fallback when a proxy answers without JSON', async () => {
    respond(new Response('<html>', { status: 502 }));
    await expect(postAuthRequest('/auth/example', {}, 'Failed')).rejects.toThrow('Failed');
  });
});
