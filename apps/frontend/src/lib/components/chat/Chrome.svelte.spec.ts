import { expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { createTestServerScope } from '$lib/test-utils/serverScope.svelte';
import Chrome from './Chrome.svelte';

vi.mock('$app/state', () => ({
  page: { url: new URL('https://chatto.test/chat/-/rooms'), params: { serverId: 'origin' } }
}));
vi.mock(
  '$lib/state/servers/scope.svelte',
  async () => (await import('$lib/test-utils/serverScope.svelte')).serverScopeModule
);
vi.mock('$lib/navigation/settingsManagementNav', () => ({
  useSettingsManagementNav: () => () => []
}));
vi.mock('./ServerSubscriptionMarker.svelte', () => ({ default: () => {} }));
vi.mock('./OwnerWelcomeDialog.svelte', () => ({ default: () => {} }));
vi.mock('./ServerHeader.svelte', () => ({ default: () => {} }));
vi.mock('./MyThreadsNavItem.svelte', () => ({ default: () => {} }));
vi.mock('$lib/RoomList.svelte', () => ({ default: () => {} }));
vi.mock('$lib/components/CurrentUserBar.svelte', () => ({ default: () => {} }));

it('marks Rooms as the current sidebar link instead of Overview on the directory route', async () => {
  createTestServerScope({
    serverId: 'origin',
    canConnect: false,
    store: { realtimeSync: { hasDisplayableView: true } }
  });
  const { getByRole } = await render(Chrome);
  await expect
    .element(getByRole('link', { name: 'Rooms' }))
    .toHaveAttribute('aria-current', 'page');
  await expect.element(getByRole('link', { name: 'Overview' })).not.toHaveAttribute('aria-current');
});
