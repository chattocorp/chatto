import '../../app.css';
import { createRawSnippet } from 'svelte';
import { describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import type { PublicServerInfo } from '@chatto/client/api/server';
import AuthLayout from './AuthLayout.svelte';

const children = createRawSnippet(() => ({ render: () => '<form>Sign-in form</form>' }));

const serverInfo: Pick<
  PublicServerInfo,
  'name' | 'iconUrl' | 'bannerUrl' | 'description' | 'welcomeMessage'
> = {
  name: 'Example',
  iconUrl: null,
  bannerUrl: null,
  description: 'Directory blurb',
  welcomeMessage: '**Welcome** to Example.'
};

describe('AuthLayout server branding', () => {
  it('shows the welcome message and not the description on sign-in pages', async () => {
    const rendered = await render(AuthLayout, { children, title: 'Sign in', serverInfo });
    await expect
      .element(rendered.getByText('Welcome', { exact: true }).first())
      .toBeInTheDocument();
    expect(rendered.container.textContent).not.toContain('Directory blurb');
  });

  it('shows the welcome message in a limited viewport in compact sign-in windows', async () => {
    const rendered = await render(AuthLayout, {
      children,
      title: 'Sign in',
      serverInfo,
      compact: true
    });
    const welcome = rendered.getByTestId('compact-welcome-message');
    await expect.element(welcome).toBeVisible();
    await expect.element(welcome.getByText('Welcome', { exact: true })).toBeVisible();
    expect(rendered.container.textContent).not.toContain('Directory blurb');
  });

  it('shows no branding area in compact windows without a banner or welcome message', async () => {
    const rendered = await render(AuthLayout, {
      children,
      title: 'Sign in',
      serverInfo: { ...serverInfo, welcomeMessage: null },
      compact: true
    });
    await expect.element(rendered.getByText('Sign-in form')).toBeVisible();
    expect(rendered.container.querySelector('[data-page-reveal].mb-5')).toBeNull();
    expect(rendered.container.textContent).not.toContain('Directory blurb');
  });
});

it('renders only the public welcome emoji and restores the shortcode on failure or server change', async () => {
  const { userPreferences } = await import('$lib/state/userPreferences.svelte');
  const motion = vi.spyOn(userPreferences, 'reducedMotion', 'get').mockReturnValue(true);
  const load = vi.spyOn(window, 'fetch').mockImplementation(
    async () =>
      new Response(
        Uint8Array.from(atob('R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw=='), (c) =>
          c.charCodeAt(0)
        ),
        { headers: { 'content-type': 'image/gif' } }
      )
  );
  const welcomeMessage = '**:mYcAt:** `:MyCat:` :missing:';
  const customEmojis = [
    {
      name: 'MyCat',
      imageUrl: 'https://chat.example/assets/emoji/a/v1',
      stillUrl: 'https://chat.example/assets/emoji/a/still'
    }
  ];
  try {
    const view = await render(AuthLayout, {
      children,
      title: 'Sign In',
      compact: true,
      serverInfo: { ...serverInfo, welcomeMessage, customEmojis }
    });
    const image = () => view.container.querySelector<HTMLImageElement>('strong img');
    await expect.poll(() => image()?.naturalWidth).toBe(1);
    expect(image()?.alt).toBe(':mYcAt:');
    expect(view.container.querySelector('code')?.textContent).toBe(':MyCat:');
    expect(view.container.textContent).toContain(':missing:');
    expect(load).toHaveBeenCalledWith(
      customEmojis[0].stillUrl,
      expect.objectContaining({
        credentials: 'omit',
        referrerPolicy: 'no-referrer',
        redirect: 'error'
      })
    );
    expect(load).toHaveBeenCalledTimes(1);
    const signal = load.mock.calls[0][1]?.signal;
    await view.rerender({ serverInfo: { ...serverInfo, welcomeMessage } });
    expect(signal?.aborted).toBe(true);
    expect(image()).toBeNull();
    expect(view.container.querySelector('strong')?.textContent).toBe(':mYcAt:');
    load.mockResolvedValueOnce(new Response(null, { status: 404 }));
    await view.rerender({ serverInfo: { ...serverInfo, welcomeMessage, customEmojis } });
    await expect.poll(() => load.mock.calls.length).toBe(2);
    await expect.poll(() => view.container.querySelector('strong')?.textContent).toBe(':mYcAt:');
  } finally {
    load.mockRestore();
    motion.mockRestore();
  }
});
