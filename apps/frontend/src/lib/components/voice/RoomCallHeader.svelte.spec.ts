import { describe, expect, it, vi } from 'vitest';
import { page } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';
import { createTestServerScope } from '$lib/test-utils/serverScope.svelte';
import RoomCallHeader from './RoomCallHeader.svelte';

vi.mock(
  '$lib/state/servers/scope.svelte',
  async () => (await import('$lib/test-utils/serverScope.svelte')).serverScopeModule
);
const activity = vi.hoisted(() => ({ isInAnyCall: false }));
vi.mock('$lib/state/idle.svelte', () => ({ idleState: activity }));

async function fixture({
  canJoin = true,
  otherCall = false,
  participantNames = [] as string[]
} = {}) {
  activity.isInAnyCall = otherCall;
  const state = $state({ joined: false });
  const join = vi.fn(async () => {
    state.joined = true;
  });
  const onOpen = vi.fn();
  createTestServerScope({
    ui: {
      activeCallRooms: {
        has: () => true,
        getParticipants: () =>
          participantNames.map((name) => ({
            userId: name,
            login: name,
            displayName: name,
            isBot: false,
            avatarUrl: null
          }))
      },
      voiceCall: { join, isInCall: () => state.joined, permissionsFor: () => ({ join: canJoin }) }
    }
  });
  const view = await render(RoomCallHeader, {
    roomId: 'room',
    livekitUrl: 'wss://example.invalid',
    onOpen
  });
  return { view, join, onOpen };
}

describe('RoomCallHeader', () => {
  it('shows the roster names and counts participants beyond the first three avatars', async () => {
    const { view } = await fixture({ participantNames: ['Mina', 'Tom', 'Eve', 'Lee'] });
    await expect.element(view.getByTestId('active-call-pulse-icon')).toBeInTheDocument();
    await expect.element(view.getByRole('img', { name: '4 people in the call' })).toBeVisible();
    await expect.element(view.getByText('+1')).toBeVisible();
    expect(view.container.querySelector('[title*="Mina"]')?.textContent).toContain('Lee');
  });

  it('joins without opening the panel and opens it when requested', async () => {
    const { view, join, onOpen } = await fixture();
    expect(view.container.querySelector('[aria-expanded]')).toBeNull();
    await view.getByRole('button', { name: 'Join call' }).click();
    expect(join).toHaveBeenCalledWith('wss://example.invalid', 'room');
    expect(onOpen).not.toHaveBeenCalled();
    await expect.element(view.getByRole('region', { name: 'You’re in the call' })).toBeVisible();
    await view.getByRole('button', { name: 'Open call' }).click();
    expect(onOpen).toHaveBeenCalledOnce();
  });

  it('shows only the status to a viewer without join permission', async () => {
    const { view } = await fixture({ canJoin: false });
    expect(view.container.textContent).toContain('Active call');
    expect(view.container.querySelector('button')).toBeNull();
    expect(view.container.querySelector('[role="region"]')).toHaveAccessibleName('Active call');
  });

  it('confirms a switch before replacing the existing call', async () => {
    const { view, join, onOpen } = await fixture({ otherCall: true });
    await view.getByRole('button', { name: 'Switch call' }).click();
    const dialog = page.getByRole('dialog');
    await expect.element(dialog).toBeVisible();
    await dialog.getByRole('button', { name: 'Cancel' }).click();
    expect(join).not.toHaveBeenCalled();
    await view.getByRole('button', { name: 'Switch call' }).click();
    await dialog.getByRole('button', { name: 'Switch call' }).click();
    expect(join).toHaveBeenCalledOnce();
    expect(onOpen).not.toHaveBeenCalled();
  });
});
