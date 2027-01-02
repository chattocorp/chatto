import { expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import MotdModal from './MotdModal.svelte';

const lookup = vi.hoisted(() => vi.fn());
vi.mock('$lib/client', async () => ({
  ...(await import('$lib/test-utils/clientMock')).clientMockDefaults,
  serverRegistry: {
    tryGetStore: (id: string) =>
      id === 'owner' ? { customEmojis: { byName: { get: lookup } } } : undefined
  }
}));

it('updates the full rendered MOTD when its content changes', async () => {
  const rendered = await render(MotdModal, { motd: '**First message**', onclose: vi.fn() });
  await expect.element(rendered.getByText('First message', { exact: true })).toBeVisible();
  await rendered.rerender({ motd: '**Updated message**' });
  await expect.element(rendered.getByText('Updated message', { exact: true })).toBeVisible();
});

it('resolves shortcodes with the server that opened the dialog', async () => {
  const view = await render(MotdModal, {
    serverId: 'owner',
    motd: ':PartyCheck:',
    onclose: vi.fn()
  });
  await expect.poll(() => lookup.mock.calls).toContainEqual(['partycheck']);
  await expect.element(view.getByText(':PartyCheck:')).toBeVisible();
});
