import '../../app.css';
import { expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { tick } from 'svelte';
import { testSnippet } from '$lib/test-utils';
import ContextMenu from './ContextMenu.svelte';
import FloatingPopover from './FloatingPopover.svelte';

it.each(['left', 'right'])('overlaps the parent frame at the %s viewport edge', async (edge) => {
  const left = edge === 'left' ? 8 : window.innerWidth - 104;
  const right = left + 96;
  const { container } = await render(FloatingPopover, {
    props: {
      anchor: { left, right, top: 40, bottom: 72 },
      anchorPlacement: 'side',
      class: 'menu w-32',
      children: testSnippet('<div>More actions</div>')
    }
  });
  await tick();
  const box = container.querySelector<HTMLElement>('[popover]')!.getBoundingClientRect();
  expect(box.top).toBe(40);
  if (edge === 'left') expect(box.left).toBe(right - 8);
  else expect(box.right).toBe(left + 8);
  expect(box.left).toBeGreaterThanOrEqual(8);
  expect(box.right).toBeLessThanOrEqual(window.innerWidth - 8);
});

it('keeps the full menu inside the viewport while its entrance is scaled', async () => {
  const { container } = await render(FloatingPopover, {
    position: { x: window.innerWidth - 8, y: window.innerHeight - 8 },
    class: 'menu overlay-enter w-64',
    onclose: vi.fn(),
    children: testSnippet('<div class="h-40">Menu content</div>')
  });
  await tick();
  const popover = container.querySelector<HTMLElement>('[popover]')!;
  const animation = popover.getAnimations()[0];
  expect(animation).toBeDefined();
  animation.pause();
  animation.currentTime = 0;
  // Let the size observer run while the surface is at its initial scale.
  await new Promise(requestAnimationFrame);
  expect(parseFloat(popover.style.left) + popover.offsetWidth).toBeLessThanOrEqual(
    window.innerWidth - 8
  );
  expect(parseFloat(popover.style.top) + popover.offsetHeight).toBeLessThanOrEqual(
    window.innerHeight - 8
  );
});

const longText = 'A long explanation that wraps onto several lines. '.repeat(6);

it('uses its full width near the inline end of the viewport, also after its content grows', async () => {
  const { container } = await render(FloatingPopover, {
    props: {
      anchor: { left: window.innerWidth - 60, top: 40, bottom: 72 },
      class: 'menu max-w-xs',
      children: testSnippet('<div data-content>Short</div>')
    }
  });
  await tick();
  const popover = container.querySelector<HTMLElement>('[popover]')!;
  const lefts: string[] = [];
  const recorder = new MutationObserver(() => lefts.push(popover.style.left));
  recorder.observe(popover, { attributeFilter: ['style'] });

  container.querySelector('[data-content]')!.textContent = longText;
  for (let frame = 0; frame < 6; frame += 1) await new Promise(requestAnimationFrame);
  recorder.disconnect();

  expect(popover.offsetWidth).toBe(320);
  expect(popover.style.left).toBe(`${window.innerWidth - 8 - 320}px`);
  // The first resize moves the popover. It must not creep there in small steps.
  expect(new Set(lefts).size).toBe(1);
});

it('keeps a stable position when its content is wider than the viewport', async () => {
  const { container } = await render(FloatingPopover, {
    position: { x: 0, y: 0 },
    class: 'menu',
    children: testSnippet(`<div>${longText}</div>`)
  });
  await tick();
  const popover = container.querySelector<HTMLElement>('[popover]')!;
  const lefts = new Set<string>();
  for (let frame = 0; frame < 6; frame += 1) {
    await new Promise(requestAnimationFrame);
    lefts.add(popover.style.left);
  }
  expect([...lefts]).toEqual(['8px']);
});

it.each(['button', 'input'] as const)(
  'follows a %s to the top edge without covering an input',
  async (tag) => {
    const anchor = document.body.appendChild(document.createElement(tag));
    anchor.style.cssText = 'position:fixed;left:40px;bottom:10px;width:30px;height:30px';
    try {
      const { container } = await render(ContextMenu, {
        props: {
          anchor,
          onclose: vi.fn(),
          presentation: 'floating',
          children: testSnippet('<div class="h-16">Actions</div>')
        }
      });
      await tick();
      const menu = container.querySelector<HTMLElement>('[popover]')!;
      const bottom = () => parseFloat(menu.style.top) + menu.offsetHeight;
      const gap = anchor.getBoundingClientRect().top - bottom();
      expect(gap).toBeGreaterThan(0);
      anchor.style.bottom = '50%';
      await vi.waitFor(() =>
        expect(bottom()).toBeCloseTo(anchor.getBoundingClientRect().top - gap)
      );
      anchor.style.bottom = 'auto';
      anchor.style.top = '10px';
      await vi.waitFor(() =>
        expect(parseFloat(menu.style.top)).toBeCloseTo(
          tag === 'input' ? anchor.getBoundingClientRect().bottom + gap : 8
        )
      );
    } finally {
      anchor.remove();
    }
  }
);

it('clamps a tall menu when neither side has room', async () => {
  const anchor = document.body.appendChild(document.createElement('button'));
  anchor.style.cssText = 'position:fixed;top:50%;left:40px;width:30px;height:30px';
  try {
    const { container } = await render(FloatingPopover, {
      props: {
        anchor,
        onclose: vi.fn(),
        children: testSnippet('<div style="height:75vh">Actions</div>')
      }
    });
    await tick();
    const menu = container.querySelector<HTMLElement>('[popover]')!;
    const bottom = () => menu.getBoundingClientRect().bottom;
    expect(bottom()).toBeCloseTo(window.innerHeight - 8);
    anchor.style.top = '95%';
    await observeVisibility(anchor);
    await new Promise(requestAnimationFrame);
    expect(bottom()).toBeCloseTo(window.innerHeight - 8);
  } finally {
    anchor.remove();
  }
});

function observeVisibility(anchor: HTMLElement) {
  return new Promise<boolean>((resolve) => {
    const observer = new IntersectionObserver((entries) => {
      observer.disconnect();
      resolve(entries.at(-1)!.isIntersecting);
    });
    observer.observe(anchor);
  });
}

it.each(['above', 'below'])(
  'waits for a trigger starting %s the viewport before dismissing on exit',
  async (side) => {
    const anchor = document.body.appendChild(document.createElement('button'));
    const outside = side === 'above' ? '-200px' : 'calc(100vh + 200px)';
    anchor.style.cssText = `position:fixed;left:40px;top:${outside};width:30px;height:30px`;
    const onclose = vi.fn();
    try {
      const { container } = await render(FloatingPopover, {
        props: {
          anchor,
          onclose,
          scrollDismissal: 'user',
          children: testSnippet('<button>Actions</button>')
        }
      });
      await tick();
      expect(await observeVisibility(anchor)).toBe(false);
      expect(onclose).not.toHaveBeenCalled();
      const button = container.querySelector('button')!;
      const box = button.getBoundingClientRect();
      expect(document.elementFromPoint(box.x + box.width / 2, box.y + box.height / 2)).toBe(button);

      anchor.style.top = '50%';
      expect(await observeVisibility(anchor)).toBe(true);
      expect(onclose).not.toHaveBeenCalled();
      anchor.style.top = outside;
      await vi.waitFor(() => expect(onclose).toHaveBeenCalledOnce());
    } finally {
      anchor.remove();
    }
  }
);
