import { describe, expect, it } from 'vitest';
import { TimelineViewportController } from './TimelineViewportController.svelte';

describe('TimelineViewportController', () => {
  it('allows one unread separator landing per room entry', () => {
    const controller = new TimelineViewportController();
    controller.enterRoom('R1');

    expect(controller.beginUnreadEntryLanding('R1')).toBe(true);
    expect(controller.beginUnreadEntryLanding('R1')).toBe(false);

    controller.enterRoom('R1');
    expect(controller.beginUnreadEntryLanding('R1')).toBe(false);

    controller.enterRoom('R2');
    expect(controller.beginUnreadEntryLanding('R2')).toBe(true);
  });

  it.each([
    ['user scroll intent', (c: TimelineViewportController) => c.markUserScrollIntent()],
    ['jump', (c: TimelineViewportController) => c.beginJump()],
    ['composer post', (c: TimelineViewportController) => c.requestBottom()],
    ['jump to present', (c: TimelineViewportController) => c.prepareJumpToPresent()]
  ])('cancels the unread separator landing after %s', (_name, action) => {
    const controller = new TimelineViewportController();
    controller.enterRoom('R1');
    action(controller);
    expect(controller.beginUnreadEntryLanding('R1')).toBe(false);

    controller.enterRoom('R2');
    controller.beginUnreadEntryLanding('R2');
    action(controller);
    expect(controller.isUnreadEntryLandingRunning).toBe(false);
  });

  it('lands like a new entry after a retry', () => {
    const controller = new TimelineViewportController();
    controller.enterRoom('R1');
    // The pointer press on Retry reaches the scroll container first.
    controller.markUserScrollIntent();
    controller.stopFollowingBottom();
    controller.initialScrollDone = true;

    controller.retryEntry();

    expect(controller.shouldScrollToBottom).toBe(true);
    expect(controller.initialScrollDone).toBe(false);
    expect(controller.beginUnreadEntryLanding('R1')).toBe(true);
  });

  it('skips the landing for an entry that targets a message', () => {
    const controller = new TimelineViewportController();
    controller.enterRoom('R1');

    controller.skipUnreadEntryLanding('R1');

    expect(controller.beginUnreadEntryLanding('R1')).toBe(false);
    expect(controller.shouldScrollToBottom).toBe(true);
    controller.enterRoom('R2');
    expect(controller.beginUnreadEntryLanding('R2')).toBe(true);
  });

  it('keeps a landing decision made before the room entry is observed', () => {
    // On mount, the timeline can decide before it reports the room entry.
    const skipped = new TimelineViewportController();
    skipped.skipUnreadEntryLanding('R1');
    skipped.enterRoom('R1');
    expect(skipped.beginUnreadEntryLanding('R1')).toBe(false);

    const running = new TimelineViewportController();
    expect(running.beginUnreadEntryLanding('R1')).toBe(true);
    running.enterRoom('R1');
    expect(running.isUnreadEntryLandingRunning).toBe(true);
  });

  it('ignores stale bottom scroll events until the landing settles', () => {
    const controller = new TimelineViewportController();
    controller.enterRoom('R1');
    controller.beginUnreadEntryLanding('R1');
    const atBottom = {
      offset: 700,
      scrollSize: 1_000,
      viewportSize: 300,
      firstVisibleAt: null
    };

    controller.observeScroll({ ...atBottom, now: 1_000 });
    expect(controller.shouldScrollToBottom).toBe(false);

    controller.finishUnreadEntryLanding(400, 1_000);
    controller.observeScroll({ ...atBottom, now: 1_100 });
    expect(controller.shouldScrollToBottom).toBe(false);

    controller.observeScroll({ ...atBottom, now: 2_000 });
    expect(controller.shouldScrollToBottom).toBe(true);
  });

  it('follows the bottom when the unread messages fit on screen', () => {
    const controller = new TimelineViewportController();
    controller.enterRoom('R1');
    controller.beginUnreadEntryLanding('R1');

    controller.finishUnreadEntryLanding(0);

    expect(controller.shouldScrollToBottom).toBe(true);
  });

  it('resets viewport intent exactly once when entering a room', () => {
    const controller = new TimelineViewportController();
    controller.enterRoom('R1');
    controller.stopFollowingBottom();
    controller.hasNewMessages = true;
    controller.firstVisibleAt = '2026-01-01T00:00:00Z';
    controller.initialScrollDone = true;

    expect(controller.enterRoom('R1')).toBe(false);
    expect(controller.shouldScrollToBottom).toBe(false);

    expect(controller.enterRoom('R2')).toBe(true);
    expect(controller.shouldScrollToBottom).toBe(true);
    expect(controller.hasNewMessages).toBe(false);
    expect(controller.firstVisibleAt).toBeNull();
    expect(controller.initialScrollDone).toBe(false);
  });

  it('shows new-message state only when a newer tail arrives while scrolled up', () => {
    const controller = new TimelineViewportController();
    controller.enterRoom('R1');
    controller.observeNewestEvent('M1');
    controller.stopFollowingBottom();

    controller.observeNewestEvent('M2');

    expect(controller.hasNewMessages).toBe(true);
    controller.followBottom();
    expect(controller.hasNewMessages).toBe(false);
  });

  it('distinguishes user scroll-up from virtualizer corrections', () => {
    const controller = new TimelineViewportController();
    controller.enterRoom('R1');

    controller.observeScroll({
      offset: 700,
      scrollSize: 1_000,
      viewportSize: 300,
      firstVisibleAt: null,
      now: 1_000
    });
    controller.observeScroll({
      offset: 500,
      scrollSize: 1_000,
      viewportSize: 300,
      firstVisibleAt: '2026-01-01T00:00:00Z',
      now: 1_100
    });
    expect(controller.shouldScrollToBottom).toBe(true);

    controller.markUserScrollIntent(2_000);
    controller.observeScroll({
      offset: 400,
      scrollSize: 1_000,
      viewportSize: 300,
      firstVisibleAt: '2026-01-02T00:00:00Z',
      now: 2_010
    });

    expect(controller.shouldScrollToBottom).toBe(false);
    expect(controller.firstVisibleAt).toBe('2026-01-02T00:00:00Z');
  });

  it('reports a user-driven return to bottom after the scroll-up lock expires', () => {
    const controller = new TimelineViewportController();
    controller.enterRoom('R1');
    controller.observeScroll({
      offset: 700,
      scrollSize: 1_000,
      viewportSize: 300,
      firstVisibleAt: null,
      now: 1_000
    });
    controller.markUserScrollIntent(2_000);
    controller.observeScroll({
      offset: 400,
      scrollSize: 1_000,
      viewportSize: 300,
      firstVisibleAt: null,
      now: 2_010
    });

    const locked = controller.observeScroll({
      offset: 700,
      scrollSize: 1_000,
      viewportSize: 300,
      firstVisibleAt: null,
      now: 2_100
    });
    expect(locked.reachedBottom).toBe(false);
    expect(controller.shouldScrollToBottom).toBe(false);

    controller.markUserScrollIntent(2_200);
    const settled = controller.observeScroll({
      offset: 700,
      scrollSize: 1_000,
      viewportSize: 300,
      firstVisibleAt: null,
      now: 2_210
    });
    expect(settled.reachedBottom).toBe(true);
    expect(controller.shouldScrollToBottom).toBe(true);
  });

  it('fences bottom convergence by operation, room, and user intent', () => {
    const controller = new TimelineViewportController();
    controller.enterRoom('R1');
    const first = controller.beginBottomScroll();
    const second = controller.beginBottomScroll();

    expect(controller.canContinueBottomScroll(first)).toBe(false);
    expect(controller.canContinueBottomScroll(second)).toBe(true);
    controller.enterRoom('R2');
    expect(controller.canContinueBottomScroll(second)).toBe(false);

    const third = controller.beginBottomScroll();
    controller.markUserScrollIntent(1_000);
    expect(controller.canContinueBottomScroll(third)).toBe(false);
    controller.completeBottomScroll(third);
    expect(controller.initialScrollDone).toBe(false);
  });

  it('makes jump and composer transitions explicit', () => {
    const controller = new TimelineViewportController();
    controller.enterRoom('R1');

    controller.beginJump();
    expect(controller.shouldScrollToBottom).toBe(false);
    expect(controller.initialScrollDone).toBe(true);

    controller.settleJump(20);
    expect(controller.shouldScrollToBottom).toBe(true);

    controller.stopFollowingBottom();
    controller.requestBottom();
    expect(controller.shouldScrollToBottom).toBe(true);

    controller.prepareJumpToPresent();
    expect(controller.initialScrollDone).toBe(false);
  });

  it('ignores a wheel gesture from before the click when the window changes', () => {
    const controller = new TimelineViewportController();
    controller.enterRoom('R1');
    controller.markUserScrollIntent(1_000);
    const list = { scrollSize: 1_000, viewportSize: 300, firstVisibleAt: null };
    controller.observeScroll({ ...list, offset: 500, now: 1_010 });
    controller.prepareJumpToPresent();
    const token = controller.beginBottomScroll();
    // Replacing the list clamps its old offset before the first scroll frame.
    controller.observeScroll({ ...list, offset: 0, now: 1_200 });
    expect(controller.canContinueBottomScroll(token)).toBe(true);
  });

  it('does not follow the bottom of a page with newer messages still missing', () => {
    const controller = new TimelineViewportController();
    controller.enterRoom('R1');
    controller.beginJump();
    controller.markUserScrollIntent(1_000);
    const result = controller.observeScroll(
      { offset: 700, scrollSize: 1_000, viewportSize: 300, firstVisibleAt: null, now: 1_010 },
      false
    );
    expect(result.reachedBottom).toBe(false);
    expect(controller.shouldScrollToBottom).toBe(false);
  });

  it('detects bottom drift after a hidden tab resumes', () => {
    const controller = new TimelineViewportController();
    controller.enterRoom('R1');
    const token = controller.beginBottomScroll();
    controller.completeBottomScroll(token);

    controller.reconcileAfterTabResume(100);

    expect(controller.shouldScrollToBottom).toBe(false);
  });
});
