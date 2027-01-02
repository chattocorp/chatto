import { describe, expect, it } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { createRawSnippet } from 'svelte';
import { q } from '$lib/test-utils';
import PaneHeader from './PaneHeader.svelte';
import '../../app.css';
import { cdp, page } from 'vitest/browser';

const actions = createRawSnippet(() => ({
  render: () =>
    '<div><button type="button" data-testid="members">Members</button><button type="button">Call</button></div>'
}));
const collapsedActions = createRawSnippet(() => ({
  render: () => '<button type="button" data-testid="active-call">Active call</button>'
}));

describe('PaneHeader responsive actions', () => {
  it.each([false, true])('sizes back links and buttons for touch=%s', async (touch) => {
    await cdp().send('Emulation.setTouchEmulationEnabled', { enabled: touch });
    try {
      const link = await render(PaneHeader, { props: { title: 'Settings', backHref: '#' } });
      const button = await render(PaneHeader, { props: { title: 'Thread', onBack: () => {} } });
      for (const width of [320, 1280]) {
        await page.viewport(width, 800);
        for (const control of [
          link.getByRole('link', { name: 'Back' }),
          button.getByRole('button', { name: 'Back' })
        ]) {
          await expect.element(control).toHaveStyle({
            width: touch ? '44px' : '40px',
            height: touch ? '44px' : '40px'
          });
        }
      }
    } finally {
      await cdp().send('Emulation.setTouchEmulationEnabled', { enabled: false });
      await page.viewport(1280, 720);
    }
  });

  it('reclaims only opted-in header space on mobile and restores it on close', async () => {
    await cdp().send('Emulation.setTouchEmulationEnabled', { enabled: true });
    await page.viewport(390, 800);
    const optedIn = await render(PaneHeader, { props: { title: 'Room', hideOnKeyboard: true } });
    const normal = await render(PaneHeader, { props: { title: 'Thread', onBack: () => {} } });
    const header = optedIn.container.firstElementChild!;
    const height = header.getBoundingClientRect().height;
    expect(height).toBeGreaterThan(0);
    try {
      document.body.setAttribute('data-keyboard-open', '');
      await expect.element(q(optedIn.container, 'h1')).not.toBeVisible();
      expect(header.getBoundingClientRect().height).toBe(0);
      await expect.element(normal.getByRole('button', { name: 'Back' })).toBeVisible();

      await page.viewport(1024, 800);
      await expect.element(optedIn.getByRole('heading', { name: 'Room' })).toBeVisible();
      await page.viewport(390, 800);
      document.body.removeAttribute('data-keyboard-open');
      await expect.element(optedIn.getByRole('heading', { name: 'Room' })).toBeVisible();
      expect(header.getBoundingClientRect().height).toBe(height);
    } finally {
      await cdp().send('Emulation.setTouchEmulationEnabled', { enabled: false });
      document.body.removeAttribute('data-keyboard-open');
      await page.viewport(1280, 720);
    }
  });

  it('expands inline and restores focus on Escape', async () => {
    const { container, getByRole } = await render(PaneHeader, {
      props: { title: 'General', collapseActions: true, actions, collapsedActions }
    });
    container.style.width = '390px';

    const toggle = getByRole('button', { name: 'Pane actions' });
    await expect.element(toggle).toHaveAttribute('aria-expanded', 'false');
    await expect.element(getByRole('button', { name: 'Active call' })).toBeVisible();
    await expect.element(q(container, '[data-testid="members"]')).not.toBeVisible();
    const header = container.querySelector('[data-page-reveal]')!;
    const height = header.getBoundingClientRect().height;

    await toggle.click();
    await expect.element(getByRole('button', { name: 'Members' })).toBeVisible();
    await expect.element(getByRole('button', { name: 'Active call' })).not.toBeInTheDocument();
    expect(header.getBoundingClientRect().height).toBe(height);

    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', cancelable: true }));
    await expect.element(toggle).toHaveAttribute('aria-expanded', 'false');
    await expect.element(toggle).toHaveFocus();
  });

  it.each([
    [true, 32],
    ['wide', 48]
  ] as const)('uses the pane width for collapseActions=%s', async (collapseActions, cutoff) => {
    const { container, getByRole } = await render(PaneHeader, {
      props: { title: 'General', collapseActions, actions, collapsedActions }
    });
    container.style.width = cutoff + 'rem';
    await expect.element(getByRole('button', { name: 'Members' })).toBeVisible();
    await expect.element(q(container, '[aria-controls]')).not.toBeVisible();
    await expect.element(q(container, '[data-testid="active-call"]')).not.toBeVisible();

    container.style.width = `calc(${cutoff}rem - 1px)`;
    await expect.element(getByRole('button', { name: 'Pane actions' })).toBeVisible();
    await expect.element(q(container, '[data-testid="members"]')).not.toBeVisible();
    await expect.element(getByRole('button', { name: 'Active call' })).toBeVisible();
  });

  it('keeps actions inline unless the consumer enables collapse', async () => {
    const { container, getByRole } = await render(PaneHeader, {
      props: { title: 'General', actions }
    });
    container.style.width = '390px';
    await expect.element(getByRole('button', { name: 'Members' })).toBeVisible();
    await expect.element(getByRole('button', { name: 'Pane actions' })).not.toBeInTheDocument();
  });
});

describe('PaneHeader title truncation', () => {
  it('shrinks the subtitle before the title', async () => {
    await page.viewport(1024, 800);
    const { container } = await render(PaneHeader, {
      props: {
        title: 'Helper Bot',
        subtitle: '@a_very_long_username_that_does_not_fit_beside_the_title_bot',
        actions
      }
    });
    (container as HTMLElement).style.width = '360px';

    const [title, subtitle] = container.querySelectorAll<HTMLElement>('.truncate');
    expect(subtitle.textContent).toContain('@a_very_long_username');
    expect(title.scrollWidth).toBeLessThanOrEqual(title.clientWidth);
    expect(subtitle.scrollWidth).toBeGreaterThan(subtitle.clientWidth);
  });

  it('truncates a title that alone is wider than the row', async () => {
    await page.viewport(1024, 800);
    const { container } = await render(PaneHeader, {
      props: { title: 'A display name that is much too long for this narrow header row' }
    });
    (container as HTMLElement).style.width = '240px';

    const title = q(container, 'h1 bdi')!;
    expect(title.scrollWidth).toBeGreaterThan(title.clientWidth);
    expect(container.firstElementChild!.scrollWidth).toBeLessThanOrEqual(240);
  });
});
