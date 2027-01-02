import '../../app.css';
import { describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import IconButton from './IconButton.svelte';

const icon = 'icon-[uil--times]';

describe('IconButton', () => {
  it('names a button that does not submit forms by default', async () => {
    const onclick = vi.fn();
    const { container } = await render(IconButton, { icon, label: 'Close', onclick });
    const button = container.querySelector('button')!;
    expect(button.type).toBe('button');
    expect(button.getAttribute('aria-label')).toBe('Close');
    expect(button.title).toBe('Close');
    button.click();
    expect(onclick).toHaveBeenCalledOnce();
  });

  it('passes native attributes through', async () => {
    const { container } = await render(IconButton, {
      icon,
      label: 'Create',
      type: 'submit',
      disabled: true
    });
    const button = container.querySelector('button')!;
    expect(button.type).toBe('submit');
    expect(button.disabled).toBe(true);
  });

  it('announces a menu button only when menu state is set', async () => {
    const plain = (await render(IconButton, { icon, label: 'Plain' })).container.querySelector(
      'button'
    )!;
    expect(plain.hasAttribute('aria-haspopup')).toBe(false);
    const menu = (
      await render(IconButton, {
        icon,
        label: 'Menu',
        menuExpanded: false
      })
    ).container.querySelector('button')!;
    expect(menu.getAttribute('aria-haspopup')).toBe('menu');
    expect(menu.getAttribute('aria-expanded')).toBe('false');
  });

  it('renders a link when href is set', async () => {
    const { container } = await render(IconButton, { icon, label: 'Settings', href: '/settings' });
    expect(container.querySelector('button')).toBeNull();
    expect(container.querySelector('a')!.getAttribute('aria-label')).toBe('Settings');
  });

  it.each([
    ['sm', 32],
    ['md', 40]
  ] as const)('keeps a square %s target of %i px', async (size, pixels) => {
    const { container } = await render(IconButton, { icon, label: 'Close', size });
    const { width, height } = container.querySelector('button')!.getBoundingClientRect();
    expect([width, height]).toEqual([pixels, pixels]);
  });
});
