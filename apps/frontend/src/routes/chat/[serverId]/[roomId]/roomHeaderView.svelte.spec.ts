import { describe, expect, it } from 'vitest';
import { NEW_TOPIC_HEADER_ROUTE, roomHeaderRoute, RoomHeaderViews } from './roomHeaderView.svelte';

describe('RoomHeaderViews', () => {
  it('shows the newest registered view until it unregisters', () => {
    const views = new RoomHeaderViews();
    expect(views.viewFor('T1')).toBeNull();
    const removeFirst = views.register(() => ({ route: 'T1', title: 'First' }));
    const removeSecond = views.register(() => ({ route: 'T1', title: 'Second' }));
    expect(views.viewFor('T1')?.title).toBe('Second');
    removeSecond();
    expect(views.viewFor('T1')?.title).toBe('First');
    removeFirst();
    expect(views.viewFor('T1')).toBeNull();
  });

  it('shows a view only on its own thread route', () => {
    const views = new RoomHeaderViews();
    views.register(() => ({ route: 'T1', title: 'Topic' }));
    expect(views.viewFor('T1')?.title).toBe('Topic');
    expect(views.viewFor('T2')).toBeNull();
    expect(views.viewFor(null)).toBeNull();
  });

  it('follows the state that the view getter reads', () => {
    const views = new RoomHeaderViews();
    let title = $state('Topic');
    views.register(() => ({ route: 'T1', title }));
    expect(views.viewFor('T1')?.title).toBe('Topic');
    title = 'Renamed';
    expect(views.viewFor('T1')?.title).toBe('Renamed');
  });

  it('keys the new-topic page apart from thread routes', () => {
    expect(roomHeaderRoute('T1', false)).toBe('T1');
    expect(roomHeaderRoute(undefined, true)).toBe(NEW_TOPIC_HEADER_ROUTE);
    expect(roomHeaderRoute(null, false)).toBeNull();
    const views = new RoomHeaderViews();
    views.register(() => ({ route: NEW_TOPIC_HEADER_ROUTE, title: 'New topic' }));
    expect(views.viewFor(roomHeaderRoute(undefined, true))?.title).toBe('New topic');
    expect(views.viewFor(roomHeaderRoute('T1', false))).toBeNull();
  });
});
