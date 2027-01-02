import '../../app.css';
import { createRawSnippet } from 'svelte';
import { expect, it } from 'vitest';
import { render } from 'vitest-browser-svelte';
import Hint from './Hint.svelte';

const children = createRawSnippet(() => ({
  render: () => '<span data-testid="text">Request a new link.</span>'
}));

it('shows its tone on the icon and keeps the text in the normal color', async () => {
  const { container } = await render(Hint, {
    props: { tone: 'danger', title: 'Invalid link', children }
  });
  const color = (selector: string) => getComputedStyle(container.querySelector(selector)!).color;
  const box = container.querySelector('div')!;

  expect(container.querySelector('p')?.textContent).toBe('Invalid link');
  expect(container.querySelector('.iconify')?.className).toContain('text-danger');
  expect(color('[data-testid="text"]')).toBe(getComputedStyle(box).color);
  expect(color('.iconify')).not.toBe(getComputedStyle(box).color);
});

it('has no heading without a title', async () => {
  const { container } = await render(Hint, { props: { children } });
  expect(container.querySelector('p')).toBeNull();
});
