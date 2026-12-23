import { beforeEach, describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { SvelteSet } from 'svelte/reactivity';
import ServerSignOutModal from './ServerSignOutModal.svelte';

const supported = new SvelteSet<string>();
const mocks = vi.hoisted(() => ({ signOut: vi.fn(), close: vi.fn() }));
vi.mock('$lib/client', async () => ({
  ...(await import('$lib/test-utils/clientMock')).clientMockDefaults,
  serverRegistry: {
    tryGetStore: (id: string) => ({
      serverInfo: {
        supportsPersonalApiKeys: true,
        get supportsAllSessionsSignOut() {
          return supported.has(id);
        }
      }
    })
  }
}));
vi.mock('$lib/auth/serverSignOut.svelte', () => ({
  isSigningOut: () => false,
  signOutOfServer: mocks.signOut
}));
beforeEach(() => {
  supported.clear();
  vi.clearAllMocks();
});

describe('server sign-out scope', () => {
  it.each([false, true])('defaults to this device with server support=%s', async (support) => {
    if (support) supported.add('remote');
    const view = render(ServerSignOutModal, { serverId: 'remote', onclose: mocks.close });
    expect(view.container.querySelectorAll('[role="radio"]')).toHaveLength(support ? 2 : 0);
    if (support)
      await expect
        .element(view.getByRole('radio', { name: 'This device' }))
        .toHaveAttribute('aria-checked', 'true');
    await view.getByRole('button', { name: 'Sign out of server', exact: true }).click();
    expect(mocks.signOut).toHaveBeenCalledWith('remote', undefined);
  });

  it('confirms all devices and apps only after the user selects that scope', async () => {
    supported.add('remote');
    const view = render(ServerSignOutModal, { serverId: 'remote', onclose: mocks.close });
    await view.getByRole('radio', { name: 'All devices and apps' }).click();
    await expect
      .element(
        view.getByText(
          'This device and all other devices and apps will be signed out of this server.'
        )
      )
      .toBeVisible();
    await expect
      .element(view.getByText('This also revokes all your personal API keys.'))
      .toBeVisible();
    expect(mocks.signOut).not.toHaveBeenCalled();
    await view.getByRole('button', { name: 'Sign out of server', exact: true }).click();
    expect(mocks.signOut).toHaveBeenCalledWith('remote', { allSessions: true });
  });

  it('does not send global logout after support disappears', async () => {
    supported.add('remote');
    const view = render(ServerSignOutModal, { serverId: 'remote', onclose: mocks.close });
    await view.getByRole('radio', { name: 'All devices and apps' }).click();
    supported.clear();
    await expect
      .element(view.getByRole('radio', { name: 'All devices and apps' }))
      .not.toBeInTheDocument();
    await view.getByRole('button', { name: 'Sign out of server', exact: true }).click();
    expect(mocks.signOut).toHaveBeenCalledWith('remote', undefined);
  });

  it('cancels without signing out', async () => {
    const view = render(ServerSignOutModal, { serverId: 'remote', onclose: mocks.close });
    await view.getByRole('button', { name: 'Cancel', exact: true }).click();
    await vi.waitFor(() => expect(mocks.close).toHaveBeenCalled());
    expect(mocks.signOut).not.toHaveBeenCalled();
  });
});
