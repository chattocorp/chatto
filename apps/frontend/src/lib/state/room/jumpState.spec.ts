import { describe, expect, it } from 'vitest';
import type { JumpResult, MessagesStore } from '@chatto/client/room/messages/MessagesStore';
import { JumpToMessageState } from './jumpState';

function fakeStore(result: JumpResult) {
  return { jumpToMessage: async () => result } as unknown as MessagesStore;
}

describe('JumpToMessageState', () => {
  it('scrolls to a message in the current or a replacement window', async () => {
    const state = new JumpToMessageState();
    await expect(state.show(fakeStore({ status: 'shown' }), 'm1')).resolves.toBe('shown');
    expect(state.scrollToEventId).toBe('m1');

    const loaded = fakeStore({ status: 'loaded', hasNewer: true, hasOlder: true });
    await expect(state.show(loaded, 'm2')).resolves.toBe('loaded');
    expect(state.scrollToEventId).toBe('m2');
    state.reset();
    expect(state.scrollToEventId).toBeNull();
  });

  it('clears a missing target but leaves the target of a superseding jump alone', async () => {
    const state = new JumpToMessageState();
    state.scrollToEventId = 'previous';
    await expect(state.show(fakeStore({ status: 'superseded' }), 'm2')).resolves.toBe('superseded');
    expect(state.scrollToEventId).toBe('previous');

    await expect(state.show(fakeStore({ status: 'missing' }), 'm2')).resolves.toBe('missing');
    expect(state.scrollToEventId).toBeNull();
  });
});
