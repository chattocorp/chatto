import { flushSync } from 'svelte';
import { describe, expect, it } from 'vitest';
import { RoomHeaderViews } from './roomHeaderView.svelte';

describe('RoomHeaderViews', () => {
  it('shows the newest registered view until it unregisters', () => {
    const views = new RoomHeaderViews();
    expect(views.viewFor('T1')).toBeNull();
    const removeFirst = views.register(() => ({ threadId: 'T1', title: 'First' }));
    const removeSecond = views.register(() => ({ threadId: 'T1', title: 'Second' }));
    expect(views.viewFor('T1')?.title).toBe('Second');
    removeSecond();
    expect(views.viewFor('T1')?.title).toBe('First');
    removeFirst();
    expect(views.viewFor('T1')).toBeNull();
  });

  it('shows a view only on its own thread route', () => {
    const views = new RoomHeaderViews();
    views.register(() => ({ threadId: 'T1', title: 'Topic' }));
    expect(views.viewFor('T1')?.title).toBe('Topic');
    expect(views.viewFor('T2')).toBeNull();
    expect(views.viewFor(null)).toBeNull();
  });

  it('lets an effect register without depending on other registrations', () => {
    const views = new RoomHeaderViews();
    let runs = 0;
    const cleanup = $effect.root(() => {
      $effect(() => {
        runs++;
        return views.register(() => ({ threadId: 'T1', title: 'Topic' }));
      });
    });
    flushSync();
    const removeOther = views.register(() => ({ threadId: 'T2', title: 'Other' }));
    flushSync();
    removeOther();
    flushSync();
    expect(runs).toBe(1);
    cleanup();
    expect(views.viewFor('T1')).toBeNull();
  });
});
