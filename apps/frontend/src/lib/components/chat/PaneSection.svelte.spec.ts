import '../../../app.css';
import { userPreferences } from '$lib/state/userPreferences.svelte';
import { render } from 'vitest-browser-svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { q, testSnippet } from '$lib/test-utils';
import PaneSection from './PaneSection.svelte';

const items = [{ id: 'general' }, { id: 'announcements' }];

beforeEach(() => localStorage.clear());
afterEach(() => vi.restoreAllMocks());

describe('PaneSection', () => {
  it('centres the disclosure icon above the icons and text symbols of its items', async () => {
    const { container } = await render(PaneSection, {
      label: 'Rooms',
      persistKey: 'test:pane-section:alignment',
      items: [{ id: 'general' }],
      item: testSnippet(
        `<div>
          <span class="sidebar-item"><span class="iconify sidebar-icon icon-[uil--globe]"></span>Icon</span>
          <span class="sidebar-item"><span class="sidebar-icon">#</span>Symbol</span>
        </div>`
      )
    });
    const boxes = Array.from(container.querySelectorAll('.sidebar-icon'), (icon) =>
      icon.getBoundingClientRect()
    );
    expect(boxes).toHaveLength(3);
    const [heading, ...items] = boxes;
    for (const item of items) {
      expect(item.left).toBeCloseTo(heading.left, 1);
      expect(item.width).toBeCloseTo(heading.width, 1);
    }
  });

  it('shows untitled content without a disclosure or persistence key', async () => {
    const { container, rerender } = await render(PaneSection, {
      items,
      defaultCollapsed: true,
      maxHeight: '12rem',
      backgroundClass: 'bg-action/8',
      item: testSnippet('<span data-testid="room-entry">Room</span>'),
      content: testSnippet('<p data-testid="roster">Participants</p>')
    });
    const section = container.querySelector('[data-testid="pane-section"]')!;
    expect(section).toHaveClass('bg-action/8');
    expect(section.querySelector('[role="region"]')).toBeNull();
    expect(section.querySelector('[role="group"]')).toHaveAttribute('tabindex', '0');
    expect(section.querySelector('[aria-expanded]')).toBeNull();
    expect(section.querySelector('[inert]')).toBeNull();
    expect(section.querySelectorAll('[data-testid="room-entry"]')).toHaveLength(2);
    // A caller can remove the title while retaining a stored preference.
    const persistKey = 'test:pane-section:formerly-titled';
    await rerender({ label: 'Rooms', persistKey, defaultCollapsed: false });
    const toggle = section.querySelector<HTMLButtonElement>('[aria-expanded]')!;
    toggle.click();
    await expect.element(toggle).toHaveAttribute('aria-expanded', 'false');
    await rerender({ label: undefined });
    expect(section.querySelector('[aria-expanded]')).toBeNull();
    expect(section.querySelector('[inert]')).toBeNull();
    expect(localStorage.getItem(persistKey)).toBe('1');
  });

  it('persists its collapsed state and keeps highlighted entries visible', async () => {
    const persistKey = 'test:pane-section:collapse';
    const { container } = await render(PaneSection, {
      props: {
        label: 'Community',
        items,
        item: testSnippet('<span data-testid="room-group-entry">Room</span>'),
        persistKey,
        testid: 'room-group-heading',
        keepVisibleWhenCollapsed: (entry) => entry.id === 'announcements'
      }
    });

    const toggle = q(container, '[data-testid="room-group-heading"]');
    await expect.element(toggle).toHaveAttribute('aria-expanded', 'true');
    expect(container.querySelectorAll('[data-testid="room-group-entry"]')).toHaveLength(2);

    toggle?.click();

    await expect.element(toggle).toHaveAttribute('aria-expanded', 'false');
    await expect
      .poll(() => container.querySelectorAll('[data-testid="room-group-entry"]').length)
      .toBe(1);
    expect(localStorage.getItem(persistKey)).toBe('1');
  });

  it('keeps free-form content mounted and inert while collapsed', async () => {
    const { container } = await render(PaneSection, {
      props: {
        label: 'Bio',
        items: [],
        content: testSnippet('<p data-testid="bio-content">Development assistant</p>'),
        persistKey: 'test:pane-section:content',
        testid: 'bio-toggle'
      }
    });
    const content = q(container, '[data-testid="bio-content"]');
    const toggle = q(container, '[data-testid="bio-toggle"]');
    toggle?.click();
    await expect.element(toggle).toHaveAttribute('aria-expanded', 'false');
    expect(q(container, '[data-testid="bio-content"]')).toBe(content);
    expect(content?.closest('[inert]')).not.toBeNull();
    toggle?.click();
    await expect.element(toggle).toHaveAttribute('aria-expanded', 'true');
    expect(q(container, '[data-testid="bio-content"]')).toBe(content);
    expect(content?.closest('[inert]')).toBeNull();
  });

  it('draws a full-width divider when it follows another room group', async () => {
    const { container } = await render(PaneSection, {
      props: {
        label: 'Community',
        items,
        item: testSnippet('<span>Room</span>'),
        persistKey: 'test:pane-section:divider',
        separated: true
      }
    });

    const section = q(container, '[data-testid="pane-section"]');
    expect(section?.classList).toContain('border-t');
    expect(section?.classList).toContain('border-border');
  });

  it('mirrors its collapsed inline-end disclosure icon in RTL', async () => {
    const { container } = await render(PaneSection, {
      props: {
        label: 'Community',
        items,
        item: testSnippet('<span>Room</span>'),
        persistKey: 'test:pane-section:rtl',
        defaultCollapsed: true
      }
    });

    const icon = q(container, '.iconify');
    expect(icon?.classList).toContain('icon-[uil--angle-right-b]');
    expect(icon?.classList).toContain('rtl:-scale-x-100');
    expect(icon?.classList).not.toContain('rotate-90');
  });
});

// Observe actual browser animation keyframes, not only the final collapsed DOM.
describe('section motion', () => {
  it('slides the whole collection', async () => {
    const animate = vi.spyOn(Element.prototype, 'animate');
    const { container } = await render(PaneSection, {
      label: 'Animated',
      items,
      item: testSnippet('<div style="height: 40px">Room</div>'),
      persistKey: 'test:room-group-motion'
    });
    const toggle = q(container, 'button')!;
    // Ignore initial component intros. This check targets a user disclosure action.
    await Promise.all(
      container.getAnimations({ subtree: true }).map((animation) => animation.finished)
    );
    animate.mockClear();
    toggle.click();
    await expect
      .poll(() =>
        animate.mock.calls.some(
          ([frames]) => Array.isArray(frames) && frames.some((frame) => 'height' in frame)
        )
      )
      .toBe(true);
    await expect.poll(() => container.textContent?.includes('Room')).toBe(false);
    animate.mockClear();
    toggle.click();
    await expect
      .poll(() =>
        animate.mock.calls.some(
          ([frames]) => Array.isArray(frames) && frames.some((frame) => 'height' in frame)
        )
      )
      .toBe(true);
    animate.mockRestore();
  });
});

it('slides hidden rows while a highlighted row stays visible', async () => {
  const animate = vi.spyOn(Element.prototype, 'animate');
  const { container } = await render(PaneSection, {
    label: 'Highlighted',
    items,
    item: testSnippet('<div style="height: 40px" data-room>Room</div>'),
    persistKey: 'test:room-group-motion:highlighted',
    keepVisibleWhenCollapsed: (entry) => entry.id === 'general'
  });
  await Promise.all(
    container.getAnimations({ subtree: true }).map((animation) => animation.finished)
  );
  animate.mockClear();
  q(container, 'button')!.click();
  await expect
    .poll(() =>
      animate.mock.calls.some(
        ([frames]) => Array.isArray(frames) && frames.some((frame) => 'height' in frame)
      )
    )
    .toBe(true);
  await expect.poll(() => container.querySelectorAll('[data-room]').length).toBe(1);
});

it('slides a footer-only section and can reverse an unfinished collapse', async () => {
  const { container } = await render(PaneSection, {
    label: 'Footer',
    items: [],
    item: testSnippet(''),
    footer: testSnippet('<div style="height: 120px" data-footer>More rooms</div>'),
    persistKey: 'test:room-group-motion:footer'
  });
  await Promise.all(
    container.getAnimations({ subtree: true }).map((animation) => animation.finished)
  );
  const toggle = q(container, 'button')!;
  toggle.click();
  await expect
    .poll(() =>
      container
        .getAnimations({ subtree: true })
        .some((animation) =>
          (animation.effect as KeyframeEffect).getKeyframes().some((frame) => 'height' in frame)
        )
    )
    .toBe(true);
  toggle.click();
  await expect.element(toggle).toHaveAttribute('aria-expanded', 'true');
  await expect.element(q(container, '[data-footer]')).toBeVisible();
  await Promise.all(
    container
      .getAnimations({ subtree: true })
      .map((animation) => animation.finished.catch(() => {}))
  );
  await expect.element(q(container, '[data-footer]')).toBeVisible();
});

it('skips spatial animations when reduced motion is requested', async () => {
  vi.spyOn(userPreferences, 'reducedMotion', 'get').mockReturnValue(true);
  const { container } = await render(PaneSection, {
    label: 'Reduced',
    items,
    item: testSnippet('<div style="height: 40px" data-room>Room</div>'),
    persistKey: 'test:room-group-motion:reduced'
  });
  q(container, 'button')!.click();
  await expect.poll(() => container.querySelectorAll('[data-room]').length).toBe(0);
  expect(
    container
      .getAnimations({ subtree: true })
      .filter(
        (animation) =>
          Number(animation.effect?.getTiming().duration) > 0 &&
          (animation.effect as KeyframeEffect).getKeyframes().some((frame) => 'height' in frame)
      )
  ).toHaveLength(0);
});
