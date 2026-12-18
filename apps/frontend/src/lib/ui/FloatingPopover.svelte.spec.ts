import '../../app.css';
import { expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { tick } from 'svelte';
import { testSnippet } from '$lib/test-utils';
import FloatingPopover from './FloatingPopover.svelte';

it.each(['left', 'right'])('overlaps the parent frame at the %s viewport edge', async (edge) => {
  const left = edge === 'left' ? 8 : window.innerWidth - 104;
  const right = left + 96;
  const { container } = render(FloatingPopover, {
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
  const { container } = render(FloatingPopover, {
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
