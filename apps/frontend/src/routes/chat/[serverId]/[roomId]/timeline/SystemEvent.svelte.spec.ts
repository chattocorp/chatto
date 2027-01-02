import ConversationTestHarness from '$lib/render/ConversationTestHarness.svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { page } from 'vitest/browser';
import { TimelineEventKind, type TimelineEventView } from '@chatto/client/timeline/timelineEvents';
import { loadLocaleMessages } from '$lib/i18n/messages';
import { setReactiveLocale } from '$lib/i18n/state.svelte';
import SystemEvent from './SystemEvent.svelte';
import { RoomThreadingMode } from '@chatto/client/util/roomThreading';

vi.mock('$lib/state/userProfiles.svelte', () => ({
  getLiveBotOwnerUserId: (_userId: string, fallback: string | null) => fallback,
  getLiveBio: () => null,
  getLiveTimezone: () => null,
  getLiveDisplayName: (_userId: string, fallback: string) => fallback,
  getLiveAvatarUrl: (_userId: string, fallback: string | null) => fallback,
  getLiveAvatarUrlLarge: (_userId: string, fallback: string | null) => fallback,
  isCustomStatusActive: (status: unknown) => !!status,
  getLiveCustomStatus: (_userId: string, fallback: unknown) => fallback
}));

function systemEvent(
  kind:
    | typeof TimelineEventKind.UserJoinedRoom
    | typeof TimelineEventKind.UserLeftRoom
    | typeof TimelineEventKind.RoomArchived
    | typeof TimelineEventKind.CallStarted
    | typeof TimelineEventKind.CallEnded,
  actorName = 'Alice'
): TimelineEventView {
  return {
    id: `evt-${kind}`,
    createdAt: '2026-06-15T12:00:00Z',
    actorId: 'user-1',
    actor: {
      id: 'user-1',
      login: 'alice',
      displayName: actorName,
      avatarUrl: null,
      presenceStatus: null
    },
    event: {
      kind,
      roomId: 'room-1',
      callId:
        kind === TimelineEventKind.CallStarted || kind === TimelineEventKind.CallEnded
          ? 'call-1'
          : undefined
    }
  } as unknown as TimelineEventView;
}

describe('SystemEvent', () => {
  beforeEach(async () => {
    await loadLocaleMessages('en-GB');
    setReactiveLocale('en-GB');
  });

  it.each([
    [TimelineEventKind.UserJoinedRoom, 'joined the conversation'],
    [TimelineEventKind.UserLeftRoom, 'left the conversation'],
    [TimelineEventKind.RoomArchived, 'archived the conversation'],
    [TimelineEventKind.CallStarted, 'started a call in this conversation']
  ] as const)('uses conversation wording for %s', async (kind, text) => {
    const { container } = await render(
      SystemEvent,
      {
        props: { event: systemEvent(kind) }
      },
      { wrapper: ConversationTestHarness }
    );
    expect(container.textContent).toContain(text);
  });

  it('renders member join copy with the actor name', async () => {
    const { container } = await render(SystemEvent, {
      props: { event: systemEvent(TimelineEventKind.UserJoinedRoom, 'Alice') }
    });

    expect(container.textContent).toContain('Alice joined the room');
  });

  it('renders member leave copy with the actor name', async () => {
    const { container } = await render(SystemEvent, {
      props: { event: systemEvent(TimelineEventKind.UserLeftRoom, 'Alice') }
    });

    expect(container.textContent).toContain('Alice left the room');
  });

  it('shows both names in a separate invitation row', async () => {
    const event = systemEvent(TimelineEventKind.UserJoinedRoom);
    event.event = {
      kind: TimelineEventKind.RoomInvitationCreated,
      roomId: 'room-1',
      recipient: { ...event.actor!, id: 'user-2', login: 'bob', displayName: 'Bob' }
    };
    const { container } = await render(SystemEvent, { props: { event } });
    expect(container.textContent).toContain('Alice invited Bob to this room');
  });

  it('shows who added whom in a conversation', async () => {
    const event = systemEvent(TimelineEventKind.UserJoinedRoom, 'Alice');
    event.event = {
      kind: TimelineEventKind.UserJoinedRoom,
      roomId: 'room-1',
      addedBy: { ...event.actor!, id: 'user-2', login: 'bob', displayName: 'Bob' }
    };
    const { container } = await render(SystemEvent, { props: { event } });
    expect(container.textContent).toContain('Bob added Alice');
  });

  it('shows who removed whom in a conversation', async () => {
    await loadLocaleMessages('de-DE');
    setReactiveLocale('de-DE');
    const event = systemEvent(TimelineEventKind.UserLeftRoom, 'Alice');
    event.event = {
      kind: TimelineEventKind.UserLeftRoom,
      roomId: 'room-1',
      removedBy: { ...event.actor!, id: 'user-2', login: 'bob', displayName: 'Bob' }
    };
    const { container } = await render(SystemEvent, { props: { event } });
    expect(container.textContent).toContain('Bob hat Alice entfernt');
  });

  it('renders an actor-attributed threading mode change', async () => {
    const event = systemEvent(TimelineEventKind.RoomArchived, 'Alice');
    event.event = {
      kind: TimelineEventKind.RoomThreadingModeChanged,
      roomId: 'room-1',
      threadingMode: RoomThreadingMode.ENCOURAGED
    };

    const { container } = await render(SystemEvent, { props: { event } });

    expect(container.textContent).toContain('Alice changed threading mode to Encouraged');
  });

  it('renders an unknown threading mode as Disabled', async () => {
    const event = systemEvent(TimelineEventKind.RoomArchived, 'Alice');
    event.event = {
      kind: TimelineEventKind.RoomThreadingModeChanged,
      roomId: 'room-1',
      threadingMode: 99 as RoomThreadingMode
    };

    const { container } = await render(SystemEvent, { props: { event } });

    expect(container.textContent).toContain('Alice changed threading mode to Disabled');
  });

  it('renders an actionable call-start event while its call is active', async () => {
    const onOpenCall = vi.fn();
    const { container } = await render(SystemEvent, {
      props: {
        event: systemEvent(TimelineEventKind.CallStarted, 'Alice'),
        activeCallId: 'call-1',
        onOpenCall
      }
    });

    expect(container.textContent).toContain('Alice started a call in this room');
    expect(
      container.querySelector('button')?.parentElement?.textContent?.replace(/\s+/g, ' ').trim()
    ).toBe('Alice started a call in this room · Join call');
    await page.getByRole('button', { name: 'Join call' }).click();
    expect(onOpenCall).toHaveBeenCalledOnce();
  });

  it('removes the obsolete call action after the call ends', async () => {
    const { container } = await render(SystemEvent, {
      props: {
        event: systemEvent(TimelineEventKind.CallStarted, 'Alice'),
        activeCallId: null,
        onOpenCall: vi.fn()
      }
    });

    expect(container.textContent).toContain('Alice started a call in this room');
    expect(container.querySelector('button')).toBeNull();
  });

  it('renders call-end copy without relying on the event actor', async () => {
    const event = systemEvent(TimelineEventKind.CallEnded);
    event.actor = null;

    const { container } = await render(SystemEvent, { props: { event } });

    expect(container.textContent).toContain('The active call has ended');
  });

  it.each([TimelineEventKind.UserJoinedRoom, TimelineEventKind.UserLeftRoom])(
    'does not render a missing actor for %s events',
    async (kind) => {
      const event = systemEvent(kind);
      event.actor = null;

      const { container } = await render(SystemEvent, { props: { event } });

      expect(container.querySelector('[data-event-id]')).toBeNull();
    }
  );

  it('does not render an actor marked as deleted', async () => {
    const event = systemEvent(TimelineEventKind.UserJoinedRoom);
    if (event.actor) event.actor.deleted = true;

    const { container } = await render(SystemEvent, { props: { event } });

    expect(container.querySelector('[data-event-id]')).toBeNull();
  });

  it('preserves deleted-user placeholders for other system event types', async () => {
    const event = systemEvent(TimelineEventKind.RoomArchived);
    if (event.actor) event.actor.deleted = true;

    const { container } = await render(SystemEvent, { props: { event } });

    expect(container.textContent).toContain('[deleted user] archived the room');
  });

  it('opens the user menu from the actor name on click and right-click', async () => {
    const onOpenUser = vi.fn();
    const event = systemEvent(TimelineEventKind.UserJoinedRoom, 'Alice');
    await render(SystemEvent, { props: { event, onOpenUser } });

    const name = page.getByRole('button', { name: 'Alice', exact: true });
    await name.click();
    expect(onOpenUser).toHaveBeenCalledExactlyOnceWith(event.actor, expect.any(HTMLElement));

    const contextMenu = new MouseEvent('contextmenu', {
      bubbles: true,
      cancelable: true,
      button: 2,
      clientX: 24,
      clientY: 52
    });
    name.element().dispatchEvent(contextMenu);
    expect(contextMenu.defaultPrevented).toBe(true);
    expect(onOpenUser).toHaveBeenCalledTimes(2);
    expect(onOpenUser).toHaveBeenLastCalledWith(event.actor, {
      position: { x: 24, y: 52 },
      presentation: 'auto'
    });
    name
      .element()
      .dispatchEvent(new KeyboardEvent('keydown', { bubbles: true, shiftKey: true, key: 'F10' }));
    expect(onOpenUser).toHaveBeenLastCalledWith(event.actor, name.element());
  });

  it('waits for the native context menu on touch instead of starting a separate timer', async () => {
    const onOpenUser = vi.fn();
    const event = systemEvent(TimelineEventKind.UserJoinedRoom, 'Alice');
    await render(SystemEvent, { props: { event, onOpenUser } });
    const name = page.getByRole('button', { name: 'Alice', exact: true }).element();
    vi.useFakeTimers();
    try {
      name.dispatchEvent(
        new PointerEvent('pointerdown', { pointerType: 'touch', isPrimary: true })
      );
      vi.advanceTimersByTime(600);
      expect(onOpenUser).not.toHaveBeenCalled();
      name.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true }));
      expect(onOpenUser).toHaveBeenCalledOnce();
    } finally {
      vi.useRealTimers();
    }
  });

  it('opens the user menu from the actor avatar', async () => {
    const onOpenUser = vi.fn();
    const event = systemEvent(TimelineEventKind.CallStarted, 'Alice');
    await render(SystemEvent, { props: { event, onOpenUser } });

    await page.getByRole('button', { name: 'alice', exact: true }).click();
    expect(onOpenUser).toHaveBeenCalledExactlyOnceWith(event.actor, expect.any(HTMLElement));
  });

  it('keeps the actor name and avatar static without a user menu handler', async () => {
    const { container } = await render(SystemEvent, {
      props: { event: systemEvent(TimelineEventKind.UserJoinedRoom, 'Alice') }
    });

    expect(container.querySelector('button')).toBeNull();
  });

  it('keeps the deleted-user placeholder static', async () => {
    const event = systemEvent(TimelineEventKind.RoomArchived);
    if (event.actor) event.actor.deleted = true;

    const { container } = await render(SystemEvent, { props: { event, onOpenUser: vi.fn() } });

    expect(container.querySelector('button')).toBeNull();
  });

  it('localizes event copy in German', async () => {
    await loadLocaleMessages('de-DE');
    setReactiveLocale('de-DE');
    const event = systemEvent(TimelineEventKind.UserJoinedRoom, 'Alice');

    const { container } = await render(SystemEvent, { props: { event } });

    expect(container.textContent).toContain('Alice ist dem Raum beigetreten');
  });
});
