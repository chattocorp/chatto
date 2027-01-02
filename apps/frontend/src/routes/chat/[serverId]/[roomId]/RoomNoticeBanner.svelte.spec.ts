import '../../../../app.css';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { page } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';
import { RoomNotice } from '@chatto/api-types/api/v1/rooms_pb';
import { RoomNoticeStore } from '@chatto/client/room/notice';
import type { ServerConnection } from '@chatto/client/server/serverConnection';
import { loadLocaleMessages } from '$lib/i18n/messages';
import { setReactiveLocale } from '$lib/i18n/state.svelte';
import RoomNoticeBanner from './RoomNoticeBanner.svelte';
import { Timestamp } from '@bufbuild/protobuf';
import { tick } from 'svelte';

describe('RoomNoticeBanner', () => {
  beforeEach(async () => {
    localStorage.clear();
    await loadLocaleMessages('en-GB');
    setReactiveLocale('en-GB');
  });

  it('keeps the same banner mounted when privileged mode changes editing permission', async () => {
    const notice = new RoomNotice({ body: 'Stable notice', publicationId: 'p1' });
    const store = new RoomNoticeStore(
      { getAPI: () => ({ get: async () => notice }) } as unknown as ServerConnection,
      'R1'
    );
    await store.refresh();
    const view = await render(RoomNoticeBanner, {
      store,
      serverId: 'test-server',
      viewerId: 'viewer',
      canManage: false
    });
    const surface = view.container.querySelector('.origin-top')!;
    const dismiss = page.getByRole('button', { name: 'Dismiss', exact: true });
    for (const canManage of [true, false, true, false]) {
      await view.rerender({ canManage });
      expect(view.container.querySelectorAll('.origin-top')).toHaveLength(1);
      expect(view.container.querySelector('.origin-top')).toBe(surface);
      expect((surface as HTMLElement).style.position).not.toBe('absolute');
      await expect.element(dismiss).toBeVisible();
      if (canManage)
        await expect.element(page.getByRole('button', { name: 'Edit', exact: true })).toBeVisible();
      else
        await expect
          .element(page.getByRole('button', { name: 'Edit', exact: true }))
          .not.toBeInTheDocument();
    }
    await view.unmount();
    store.dispose();
  });

  it('shows a short publication time with the full date for assistive technology', async () => {
    await page.viewport(1280, 720);
    vi.useFakeTimers({ toFake: ['Date'] });
    vi.setSystemTime(new Date('2026-10-26T18:00:00Z'));
    const notice = new RoomNotice({
      body: 'Notice',
      publicationId: 'p1',
      publishedAt: Timestamp.fromDate(new Date('2026-10-26T13:05:00Z'))
    });
    const store = new RoomNoticeStore(
      { getAPI: () => ({ get: async () => notice }) } as unknown as ServerConnection,
      'R1'
    );
    await store.refresh();
    const view = await render(RoomNoticeBanner, {
      store,
      serverId: 'test-server',
      viewerId: 'viewer',
      timeSettings: { effectiveTimezone: 'Europe/Berlin', effectiveHour12: false }
    });
    await expect
      .element(view.container.querySelector('time')!)
      .toHaveAttribute('datetime', '2026-10-26T13:05:00.000Z');
    const time = view.container.querySelector('time')!;
    const [visible, full] = time.querySelectorAll('span');
    try {
      await expect.element(visible).toMatchTextContent('14:05');
      expect(visible.getAttribute('aria-hidden')).toBe('true');
      expect(full).toHaveClass('sr-only');
      expect(full.textContent).toContain('October');
      expect(full.textContent).toContain('14:05');
      expect(time.title).toBe(full.textContent?.trim());
      expect(time.textContent).not.toContain('Published');
      await expect.element(view.getByRole('button', { name: 'Dismiss' })).toBeVisible();
      view.container.style.width = '220px';
      await vi.waitFor(() => {
        expect(getComputedStyle(time).textOverflow).toBe('ellipsis');
        expect(time.getBoundingClientRect().height).toBeLessThan(30);
        expect(view.container.scrollWidth).toBeLessThanOrEqual(220);
      });
    } finally {
      vi.useRealTimers();
    }
    store.dispose();
  });
  it('fits short notices and the release handoff without scrolling in a 459px pane', async () => {
    const handoff = [
      '**Before the handoff**',
      '',
      '- Check narrow panes and touch controls.',
      '- Read the notice with the call panel open.',
      '- Confirm the composer keeps your draft.',
      '',
      'Post your findings in this room and include the viewport width.'
    ].join('\n');
    let current = new RoomNotice({ body: 'Short notice', publicationId: 'p1' });
    const store = new RoomNoticeStore(
      { getAPI: () => ({ get: async () => current }) } as unknown as ServerConnection,
      'R1'
    );
    await store.refresh();
    await page.viewport(1280, 720);
    const view = await render(RoomNoticeBanner, { store, serverId: 'server', viewerId: 'viewer' });
    view.container.style.width = '459px';
    try {
      const section = view.container.querySelector('section')!;
      const content = section.querySelector<HTMLElement>('[role="region"]')!;
      const expectNaturalHeight = () => {
        expect(content.clientHeight).toBeGreaterThan(0);
        expect(content.scrollHeight).toBe(content.clientHeight);
        const text = content.querySelector<HTMLElement>('[dir="auto"]')!;
        expect(content.clientHeight).toBeCloseTo(
          text.offsetHeight + parseFloat(getComputedStyle(content).paddingBottom),
          0
        );
        expect(section.offsetHeight).toBeLessThan(window.innerHeight * 0.4);
      };
      await vi.waitFor(expectNaturalHeight);
      const shortHeight = section.offsetHeight;
      current = new RoomNotice({ body: handoff, publicationId: 'p2' });
      await store.refresh();
      await vi.waitFor(() => {
        expect(content.querySelectorAll('li')).toHaveLength(3);
        expect(section.offsetHeight).toBeGreaterThan(shortHeight);
        expectNaturalHeight();
      });
    } finally {
      await view.unmount();
      store.dispose();
    }
  });

  it.each([
    [390, 844],
    [1280, 1200]
  ])('caps long notices and keeps the header visible at %i × %i', async (width, height) => {
    const notice = new RoomNotice({
      body: Array.from({ length: 30 }, (_, i) => `Paragraph ${i}: Read this room notice.`).join(
        '\n\n'
      ),
      publicationId: 'p1'
    });
    const store = new RoomNoticeStore(
      { getAPI: () => ({ get: async () => notice }) } as unknown as ServerConnection,
      'R1'
    );
    await store.refresh();
    await page.viewport(width, height);
    const view = await render(RoomNoticeBanner, { store, serverId: 'server', viewerId: 'viewer' });
    try {
      const section = view.container.querySelector('section')!;
      const content = section.querySelector<HTMLElement>('[role="region"]')!;
      const dismiss = section.querySelector<HTMLButtonElement>('button[aria-label="Dismiss"]')!;
      await vi.waitFor(() => {
        expect(section.offsetHeight).toBeCloseTo(Math.min(height * 0.4, 384), 0);
        expect(content.scrollHeight).toBeGreaterThan(content.clientHeight);
        expect(getComputedStyle(content).overflowY).toBe('auto');
        expect(content.tabIndex).toBe(0);
        expect(section.querySelector('.scroll-edge-fade')).toBeNull();
      });
      const headerTop = dismiss.offsetTop;
      content.scrollTop = content.scrollHeight;
      expect(content.scrollTop).toBeGreaterThan(0);
      expect(dismiss.offsetTop).toBe(headerTop);
      // Compare rendered pixels because the entrance transition scales both edges.
      const headerBottom = Math.round(dismiss.getBoundingClientRect().bottom * devicePixelRatio);
      const contentTop = Math.round(content.getBoundingClientRect().top * devicePixelRatio);
      expect(headerBottom).toBeLessThanOrEqual(contentTop);
      dismiss.click();
      await tick();
      expect(view.container.querySelector('section')).toBeNull();
    } finally {
      await page.viewport(1280, 720);
      await view.unmount();
      store.dispose();
    }
  });

  it('collapses the notice body per viewer and keeps its heading actions available', async () => {
    const notice = new RoomNotice({ body: 'Room guidance', publicationId: 'pub' });
    const store = new RoomNoticeStore(
      { getAPI: () => ({ get: async () => notice }) } as unknown as ServerConnection,
      'scoped-room'
    );
    await store.refresh();
    const props = { store, serverId: 'server', viewerId: 'reader', canManage: true };
    const view = await render(RoomNoticeBanner, props);
    const heading = view.getByRole('button', { name: 'Room notice', exact: true });
    const landmarks = view.getByRole('region', { name: 'Room notice', exact: true });
    try {
      expect(landmarks.elements()).toHaveLength(1);
      const viewport = landmarks.element();
      expect(viewport).toHaveAttribute('tabindex', '0');
      await heading.click();
      expect(viewport.closest('[inert]')).not.toBeNull();
      await expect.element(heading).toHaveAttribute('aria-expanded', 'false');
      await expect.element(view.getByRole('button', { name: 'Edit', exact: true })).toBeVisible();
      await view.rerender({ viewerId: 'other-reader' });
      await expect.element(heading).toHaveAttribute('aria-expanded', 'true');
      await view.rerender({ viewerId: 'reader' });
      await expect.element(heading).toHaveAttribute('aria-expanded', 'false');
      await view.getByRole('button', { name: 'Dismiss' }).click();
      await expect.element(heading).not.toBeInTheDocument();
    } finally {
      await view.unmount();
      store.dispose();
    }
  });

  it('restores layout and interaction when a notice is republished during dismissal', async () => {
    let current = new RoomNotice({ body: 'First notice', publicationId: 'p1' });
    const store = new RoomNoticeStore(
      { getAPI: () => ({ get: async () => current }) } as unknown as ServerConnection,
      'R1'
    );
    await store.refresh();
    const view = await render(RoomNoticeBanner, { store, serverId: 'server', viewerId: 'viewer' });
    try {
      const { container } = view;
      container.querySelector<HTMLButtonElement>('button[aria-label="Dismiss"]')!.click();
      await tick();
      expect(container.querySelector('section')).toBeNull();

      current = new RoomNotice({ body: 'Republished notice', publicationId: 'p2' });
      await store.refresh();
      await tick();
      expect(container.textContent).toContain('Republished notice');
      expect(container.offsetHeight).toBeGreaterThan(0);
      const button = container.querySelector('button')!;
      expect(getComputedStyle(button).pointerEvents).not.toBe('none');
      await page.getByRole('button', { name: 'Dismiss', exact: true }).click();
      expect(container.querySelector('section')).toBeNull();
    } finally {
      await view.unmount();
      store.dispose();
    }
  });

  it('keeps corrections dismissed, resurfaces republishing, and remembers dismissal after remount', async () => {
    let current = new RoomNotice({
      body: '**Important notice**',
      version: 'v1',
      publicationId: 'p1'
    });
    const store = new RoomNoticeStore(
      { getAPI: () => ({ get: async () => current }) } as unknown as ServerConnection,
      'R1'
    );
    await store.refresh();
    const props = { store, serverId: 'test-server', viewerId: 'viewer' };
    const view = await render(RoomNoticeBanner, props);
    await expect.element(page.getByText('Important notice', { exact: true })).toBeVisible();
    await page.getByRole('button', { name: 'Dismiss', exact: true }).click();
    current = new RoomNotice({ body: 'Corrected notice', version: 'v2', publicationId: 'p1' });
    await store.refresh();
    await expect
      .element(page.getByText('Corrected notice', { exact: true }))
      .not.toBeInTheDocument();
    await view.unmount();
    const next = await render(RoomNoticeBanner, props);
    await expect
      .element(page.getByRole('button', { name: 'Show notice', exact: true }))
      .not.toBeInTheDocument();
    expect(next.container.querySelector('section')).toBeNull();
    current = new RoomNotice({ body: 'Republished notice', version: 'v3', publicationId: 'p3' });
    await store.refresh();
    await expect.element(page.getByText('Republished notice', { exact: true })).toBeVisible();
    await page.getByRole('button', { name: 'Dismiss', exact: true }).click();
    await expect
      .element(page.getByText('Republished notice', { exact: true }))
      .not.toBeInTheDocument();
    await next.rerender({ viewerId: 'other-viewer' });
    await expect.element(page.getByText('Republished notice', { exact: true })).toBeVisible();
    store.dispose();
  });
});
