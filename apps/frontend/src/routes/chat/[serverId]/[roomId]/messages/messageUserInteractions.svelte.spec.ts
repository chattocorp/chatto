import { describe, expect, it } from 'vitest';
import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
import { MessageUserInteractionState } from './messageUserInteractions.svelte';

const member = {
  id: 'user-1',
  login: 'ada',
  displayName: 'Ada',
  avatarUrl: '',
  presenceStatus: PresenceStatus.ONLINE
};

describe('MessageUserInteractionState', () => {
  it('prefers the live room member over the event actor snapshot', () => {
    const liveMember = { ...member, displayName: 'Ada Lovelace' };
    const state = new MessageUserInteractionState(() => [liveMember]);

    state.showUser({ ...member, deleted: false }, null);

    expect(state.user).toEqual(liveMember);
  });

  it('retains an actor who is no longer in the room', () => {
    const state = new MessageUserInteractionState(() => []);

    state.showUser({ ...member, deleted: false, isBot: true }, null);

    expect(state.user).toEqual({
      ...member,
      deleted: false,
      isBot: true,
      customStatus: undefined
    });
    expect(state.hasCurrentMember(member.id)).toBe(false);
  });

  it('keeps the bot owner of an actor who is no longer in the room', () => {
    const state = new MessageUserInteractionState(() => []);

    state.showUser(
      { ...member, deleted: false, isBot: true, bot: { ownerUserId: 'owner-1' } },
      null
    );

    expect(state.user?.bot).toEqual({ ownerUserId: 'owner-1' });
  });

  it('tracks the selected user and current membership independently', () => {
    const state = new MessageUserInteractionState(() => [member]);
    const trigger = document.createElement('button');

    expect(state.hasCurrentMember('missing')).toBe(false);
    expect(state.hasCurrentMember(member.id)).toBe(true);
    state.showUser(member, trigger);
    expect(state.user).toEqual(member);
    expect(state.placement).toEqual({ anchor: trigger });

    state.close();
    expect(state.user).toBeNull();
    expect(state.placement).toBeNull();
  });
});
