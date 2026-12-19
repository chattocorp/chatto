import { afterEach, describe, expect, it, vi } from 'vitest';
import { page as browserPage } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';
import CallbackPage from './+page.svelte';

const { completeServerOAuthFlowMock, gotoMock, pageState } = vi.hoisted(() => ({
  completeServerOAuthFlowMock: vi.fn(),
  gotoMock: vi.fn(),
  pageState: {
    url: 'https://app.example/servers/callback'
  }
}));

// Page titles are tested separately from this page's partial route/server fixtures.
vi.mock('$lib/render/pageTitle', () => ({ formatPageTitle: () => 'Chatto' }));

vi.mock('$app/state', () => ({
  page: {
    get url() {
      return new URL(pageState.url);
    }
  }
}));
vi.mock('$app/navigation', () => ({
  pushState: vi.fn(),
  goto: gotoMock
}));
vi.mock('$app/paths', () => ({ resolve: (path: string) => path }));
vi.mock('$lib/auth/reauth', () => ({
  completeServerOAuthFlow: completeServerOAuthFlowMock
}));

describe('server OAuth callback page', () => {
  afterEach(() => {
    vi.restoreAllMocks();
    completeServerOAuthFlowMock.mockReset();
    gotoMock.mockReset();
  });

  it('returns a popup authorization code to the waiting main client', async () => {
    pageState.url =
      'https://app.example/servers/callback?mode=popup&code=cht_ACcode&state=state-123';
    const channel = new BroadcastChannel('chatto:oauth-popup:state-123');
    const closeSpy = vi.spyOn(window, 'close').mockImplementation(() => {});
    const response = new Promise<unknown>((resolve) => {
      channel.onmessage = (event) => resolve(event.data);
    });

    render(CallbackPage);

    await expect(response).resolves.toEqual({
      type: 'chatto:oauth-popup-response',
      state: 'state-123',
      code: 'cht_ACcode',
      error: undefined,
      errorDescription: undefined
    });
    await vi.waitFor(() => expect(closeSpy).toHaveBeenCalledOnce());
    expect(completeServerOAuthFlowMock).not.toHaveBeenCalled();
    expect(gotoMock).not.toHaveBeenCalled();
    channel.close();
  });

  it('leaves a polled callback open without broadcasting the result', async () => {
    pageState.url = 'https://app.example/servers/callback?mode=popup&code=example&state=state.poll';
    const close = vi.spyOn(window, 'close').mockImplementation(() => {});
    const broadcast = vi.spyOn(BroadcastChannel.prototype, 'postMessage');
    vi.useFakeTimers();
    try {
      render(CallbackPage);
      await vi.advanceTimersByTimeAsync(1000);
      expect(close).not.toHaveBeenCalled();
      expect(broadcast).not.toHaveBeenCalled();
      await vi.advanceTimersByTimeAsync(5 * 60_000);
      await expect.element(browserPage.getByRole('link', { name: 'Try Again' })).toBeVisible();
      expect(completeServerOAuthFlowMock).not.toHaveBeenCalled();
    } finally {
      vi.useRealTimers();
    }
  });

  it('asks the user to close a window that the browser keeps open', async () => {
    pageState.url =
      'https://app.example/servers/callback?mode=popup&code=cht_ACcode&state=state-open';
    vi.spyOn(window, 'close').mockImplementation(() => {});

    render(CallbackPage);

    await expect.element(browserPage.getByText('You can close this window now.')).toBeVisible();
  });
});
