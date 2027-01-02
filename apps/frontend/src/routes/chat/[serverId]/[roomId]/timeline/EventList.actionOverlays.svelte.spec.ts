import { beforeEach, describe, expect, it, vi } from 'vitest';
import { userEvent } from 'vitest/browser';
import { createTestServerScope } from '$lib/test-utils/serverScope.svelte';
import { render } from 'vitest-browser-svelte';
import EventListTestHarness from './EventListTestHarness.svelte';
import '../../../../../app.css';

// This spec renders the real virtua Virtualizer, so rows really unmount when they leave
// the rendered range.

vi.mock('./RoomEvent.svelte', async () => {
  const { default: RoomEvent } = await import('./EventListActionOverlayRoomEventMock.svelte');
  return { default: RoomEvent };
});

vi.mock('$lib/state/activeServer.svelte', () => ({
  getActiveServer: () => 'server-1'
}));

vi.mock(
  '$lib/state/servers/scope.svelte',
  async () => (await import('$lib/test-utils/serverScope.svelte')).serverScopeModule
);

vi.mock('$lib/state/userProfiles.svelte', () => ({
  getLiveBotOwnerUserId: (_userId: string, fallback: string | null) => fallback,
  getLiveLogin: (_userId: string, fallback: string) => fallback,
  getLiveBio: () => null,
  getLiveTimezone: () => null,
  getLiveDisplayName: (_userId: string, fallback: string) => fallback,
  getLiveAvatarUrl: (_userId: string, fallback: string | null) => fallback,
  getLiveAvatarUrlLarge: (_userId: string, fallback: string | null) => fallback,
  isCustomStatusActive: (status: unknown) => !!status,
  getLiveCustomStatus: (_userId: string, fallback: unknown) => fallback
}));

const nextFrame = () => new Promise((resolve) => requestAnimationFrame(resolve));

function row(id: string) {
  return document.querySelector<HTMLButtonElement>(`[data-event-id="${id}"]`);
}

function actionSheet() {
  return Array.from(document.querySelectorAll<HTMLButtonElement>('dialog[open] button')).find(
    (item) => item.textContent?.trim() === 'Copy message link'
  );
}

describe('EventList message action overlays', () => {
  beforeEach(() => {
    createTestServerScope({
      store: { realtimeSync: { isRecoveringSnapshot: false } },
      serverInfo: { messageEditWindowSeconds: 300 }
    });
  });

  it('closes the overlay of the message that the user opened last', async () => {
    await render(EventListTestHarness, {
      props: { eventIds: ['msg-0', 'msg-1'], scrollToEventId: null, hasReachedStart: true }
    });
    await vi.waitFor(() => expect(row('msg-1')).not.toBeNull());

    row('msg-0')!.click();
    await vi.waitFor(() => expect(actionSheet()).toBeTruthy());
    row('msg-1')!.click();
    await vi.waitFor(() => expect(document.querySelectorAll('dialog[open]')).toHaveLength(1));

    document.querySelector<HTMLDialogElement>('dialog[open]')!.close();
    await vi.waitFor(() => expect(actionSheet()).toBeUndefined());

    // The state closed too, so the next request opens a new sheet.
    row('msg-0')!.click();
    await vi.waitFor(() => expect(actionSheet()).toBeTruthy());
  });

  it.each(['join', 'leave'] as const)(
    'keeps focus when a %s group grows at either end',
    async (eventKind) => {
      const rendered = await render(EventListTestHarness, {
        props: { eventIds: ['a', 'b'], eventKind, scrollToEventId: null }
      });
      rendered.container.style.cssText = 'display: flex; flex-direction: column; height: 200px;';
      const names = () =>
        rendered.container.querySelectorAll<HTMLButtonElement>(
          '[data-testid="system-event-group"] button'
        );
      await vi.waitFor(() => expect(names()).toHaveLength(2));
      names()[0].focus();
      await userEvent.keyboard('{Tab}');
      const second = names()[1];
      expect(second).toHaveFocus();

      await rendered.rerender({ eventIds: ['a', 'b', 'c'] });
      expect(names()[1]).toBe(second);
      expect(second).toHaveFocus();

      await rendered.rerender({ eventIds: ['older', 'a', 'b', 'c', 'd'] });
      expect(names()[2]).toBe(second);
      expect(second).toHaveFocus();
    }
  );

  async function revealFifthName() {
    const rendered = await render(EventListTestHarness, {
      props: { eventIds: ['a', 'b', 'c', 'd'], eventKind: 'join', scrollToEventId: null }
    });
    rendered.container.style.cssText = 'display: flex; flex-direction: column; height: 200px;';
    const names = () =>
      rendered.container.querySelectorAll<HTMLButtonElement>(
        '[data-testid="system-event-group"] button'
      );
    await vi.waitFor(() => expect(names()).toHaveLength(4));
    const fourth = names()[3];
    fourth.focus();
    await rendered.rerender({ eventIds: ['a', 'b', 'c', 'd', 'e'] });
    expect(fourth).toHaveFocus();
    return names;
  }

  it('keeps the group open when Tab moves to the fifth name, until Show less', async () => {
    const names = await revealFifthName();
    const fifth = names()[4];
    await userEvent.keyboard('{Tab}');
    expect(fifth).toHaveFocus();
    await userEvent.keyboard('{Tab}{Enter}');
    await vi.waitFor(() => expect(names()).toHaveLength(4));
    expect(fifth.isConnected).toBe(false);
  });

  it('keeps the revealed group open on window blur and after focus leaves', async () => {
    const names = await revealFifthName();
    const fourth = names()[3];
    fourth.dispatchEvent(new FocusEvent('blur', { relatedTarget: null }));
    await nextFrame();
    expect(fourth).toHaveFocus();
    fourth.blur();
    await nextFrame();
    expect(names()).toHaveLength(6); // Five names and Show less.
  });

  it('accepts a click on the revealed fifth name', async () => {
    const names = await revealFifthName();
    const fifth = names()[4];
    const click = vi.fn();
    fifth.addEventListener('click', click);
    await userEvent.click(fifth);
    expect(click).toHaveBeenCalledOnce();
    await userEvent.keyboard('{Escape}');
  });

  async function focusOffscreenButton() {
    const rendered = await render(EventListTestHarness, {
      props: { eventIds: ['first', 'second'], scrollToEventId: null, hasReachedStart: true }
    });
    rendered.container.style.cssText = 'display: flex; flex-direction: column; height: 200px;';
    await vi.waitFor(() => expect(row('first')).not.toBeNull());
    const button = row('first')!;
    button.focus();

    await rendered.rerender({
      eventIds: ['first', 'second', ...Array.from({ length: 60 }, (_, i) => `msg-${i}`)]
    });
    await vi.waitFor(() => {
      expect(row('msg-59')).not.toBeNull();
      expect(row('second')).toBeNull();
    });
    expect(row('first')).toBe(button);
    expect(button).toHaveFocus();
    return button;
  }

  it('retains the focused button across a burst until focus moves to another row', async () => {
    await focusOffscreenButton();

    row('msg-59')!.focus();
    await vi.waitFor(() => expect(row('first')).toBeNull());
  });

  it('keeps the off-screen row mounted while Tab moves between its controls', async () => {
    const button = await focusOffscreenButton();
    const reply = document.querySelector('[data-testid="reply-first"]')!;
    await userEvent.keyboard('{Tab}');
    expect(reply).toHaveFocus();
    expect(row('first')).toBe(button);
  });

  it('keeps the off-screen row when the window loses focus until the button blurs', async () => {
    const button = await focusOffscreenButton();
    button.dispatchEvent(new FocusEvent('focusout', { bubbles: true, relatedTarget: null }));
    await nextFrame();
    expect(button).toHaveFocus();
    button.blur();
    await vi.waitFor(() => expect(row('first')).toBeNull());
  });

  it('keeps the opener mounted while focus is in the action sheet', async () => {
    const rendered = await render(EventListTestHarness, {
      props: { eventIds: ['first', 'second'], scrollToEventId: null, hasReachedStart: true }
    });
    rendered.container.style.cssText = 'display: flex; flex-direction: column; height: 200px;';
    await vi.waitFor(() => expect(row('first')).not.toBeNull());
    const button = row('first')!;
    button.focus();
    await userEvent.keyboard('{Enter}');
    await vi.waitFor(() => expect(actionSheet()).toBeTruthy());
    actionSheet()!.focus();

    await rendered.rerender({
      eventIds: ['first', 'second', ...Array.from({ length: 60 }, (_, i) => `msg-${i}`)]
    });
    await vi.waitFor(() => {
      expect(row('msg-59')).not.toBeNull();
      expect(row('second')).toBeNull();
    });
    expect(row('first')).toBe(button);
    expect(actionSheet()).toHaveFocus();
    await userEvent.keyboard('{Escape}');
    await vi.waitFor(() => expect(button).toHaveFocus());
  });

  it('keeps an overlay open after its row unmounts and closes it when the message leaves', async () => {
    const eventIds = Array.from({ length: 60 }, (_, i) => `msg-${i}`);
    const rendered = await render(EventListTestHarness, {
      props: { eventIds, scrollToEventId: null, hasReachedStart: true }
    });
    rendered.container.style.cssText = 'display: flex; flex-direction: column; height: 200px;';
    await vi.waitFor(() => expect(row('msg-59')).not.toBeNull());

    row('msg-59')!.click();
    await vi.waitFor(() => expect(actionSheet()).toBeTruthy());

    // The timeline follows its bottom, so each attempt scrolls to the top again.
    const scroller = rendered.container.querySelector<HTMLElement>(
      '[data-testid="messages-container"]'
    )!;
    await vi.waitFor(async () => {
      scroller.scrollTop = 0;
      await nextFrame();
      expect(row('msg-0')).not.toBeNull();
      expect(row('msg-59')).toBeNull();
    });
    expect(actionSheet()).toBeTruthy();

    await rendered.rerender({ eventIds: eventIds.slice(0, -1) });
    await vi.waitFor(() => expect(actionSheet()).toBeUndefined());
  });
});
