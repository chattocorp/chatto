import '../../app.css';
import { describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { tick } from 'svelte';
import { userEvent } from 'vitest/browser';
import ZoomableImage from './ZoomableImage.svelte';

const src = `data:image/svg+xml,${encodeURIComponent(
  '<svg xmlns="http://www.w3.org/2000/svg" width="400" height="300"></svg>'
)}`;

async function mount() {
  const view = await render(ZoomableImage, { props: { src, alt: 'Test image', onerror: vi.fn() } });
  view.container.style.width = '400px';
  view.container.style.height = '350px';
  expect(view.container.querySelector('img')?.classList.contains('skeleton')).toBe(false);
  const stage = view.container.querySelector<HTMLDivElement>('[role="group"]')!;
  await expect.poll(() => stage.clientWidth).toBe(400);
  await expect.poll(() => view.container.querySelector('img')?.naturalWidth).toBe(400);
  await new Promise<void>((resolve) => requestAnimationFrame(() => resolve()));
  return {
    query: view,
    stage,
    image: view.container.querySelector<HTMLImageElement>('img')!,
    layer: view.container.querySelector<HTMLElement>('.image-canvas-layer')!
  };
}

function pointer(stage: HTMLElement, type: string, id: number, x: number, y: number) {
  stage.dispatchEvent(
    new PointerEvent(type, {
      bubbles: true,
      pointerId: id,
      pointerType: 'touch',
      clientX: x,
      clientY: y
    })
  );
}

describe('ZoomableImage', () => {
  it('zooms below Fit and resets', async () => {
    const view = await render(ZoomableImage, { src, alt: 'Test image', onerror: vi.fn() });
    view.container.style.width = '400px';
    view.container.style.height = '350px';
    await expect.poll(() => view.container.querySelector('img')?.naturalWidth).toBe(400);
    const decrease = view.getByRole('button', { name: 'Zoom out' });
    await expect.element(decrease).toBeEnabled();
    await decrease.click();
    await expect.element(view.getByText('75%')).toBeVisible();
    await decrease.click();
    await decrease.click();
    await expect.element(view.getByText('25%')).toBeVisible();
    await expect.element(decrease).toBeDisabled();
    expect(view.container.querySelector<HTMLElement>('.image-canvas-layer')!.style.transform).toBe(
      'translate(0px, 0px) scale(0.25)'
    );
    expect(
      [...view.container.querySelectorAll('.image-canvas-fade')].every((fade) =>
        fade.classList.contains('opacity-0')
      )
    ).toBe(true);
    await view.getByRole('button', { name: 'Fit' }).click();
    await expect.element(view.getByText('100%')).toBeVisible();
    await expect.element(decrease).toBeEnabled();
  });

  it('allows Fit when wheel zoom rounds to 100%', async () => {
    const view = await mount();
    view.stage.dispatchEvent(new WheelEvent('wheel', { deltaY: -1, cancelable: true }));
    await expect.element(view.query.getByText('100%')).toBeVisible();
    await expect.element(view.query.getByRole('button', { name: 'Fit' })).toBeEnabled();
    await view.query.getByRole('button', { name: 'Fit' }).click();
    expect(view.layer.style.transform).toBe('translate(0px, 0px) scale(1)');
  });

  it('steps beyond 400% to 1600%, disables the limit, and returns to Fit', async () => {
    const view = await mount();
    const controls = view.query.container.querySelector('output')!.parentElement!;
    expect(getComputedStyle(controls).position).toBe('static');
    expect(view.stage.clientHeight).toBeLessThan(350);
    const fades = [...view.query.container.querySelectorAll('.image-canvas-fade')];
    expect(fades).toHaveLength(4);
    const increase = view.query.getByRole('button', { name: 'Zoom in' });
    const decrease = view.query.getByRole('button', { name: 'Zoom out' });
    await expect.element(decrease).toBeEnabled();
    // A real click takes a round trip to Playwright. Sixty of them can use up the
    // test timeout under load, so the steps between the checks use DOM clicks.
    const stepIn = (steps: number) => {
      const button = increase.element() as HTMLButtonElement;
      for (let step = 0; step < steps; step += 1) button.click();
    };
    await increase.click();
    await expect.element(view.query.getByText('125%')).toBeVisible();
    stepIn(11);
    await expect.element(view.query.getByText('400%')).toBeVisible();
    expect(fades.every((fade) => !fade.classList.contains('opacity-0'))).toBe(true);
    await expect.element(increase).toBeEnabled();
    stepIn(47);
    await expect.element(view.query.getByText('1575%')).toBeVisible();
    await increase.click();
    await expect.element(view.query.getByText('1600%')).toBeVisible();
    await expect.element(increase).toBeDisabled();
    await decrease.click();
    await expect.element(view.query.getByText('1575%')).toBeVisible();
    await view.query.getByRole('button', { name: 'Fit' }).click();
    await expect.element(view.query.getByText('100%')).toBeVisible();
    expect(view.layer.style.transform).toBe('translate(0px, 0px) scale(1)');
    expect(fades.every((fade) => fade.classList.contains('opacity-0'))).toBe(true);
  });

  it('keeps the wheel focal point steady and clamps dragging to the image', async () => {
    const view = await mount();
    view.stage.setPointerCapture = vi.fn();
    view.stage.hasPointerCapture = () => false;
    view.image.setPointerCapture = vi.fn();
    view.image.hasPointerCapture = (id) => id === 1;
    view.image.releasePointerCapture = vi.fn();
    const rect = view.stage.getBoundingClientRect();
    const wheel = new WheelEvent('wheel', {
      bubbles: true,
      cancelable: true,
      clientX: rect.left + 300,
      clientY: rect.top + rect.height / 2,
      deltaY: -Math.log(8) / 0.002
    });
    view.stage.dispatchEvent(wheel);
    expect(wheel.defaultPrevented).toBe(true);
    await expect.element(view.query.getByText('800%')).toBeVisible();
    expect(view.layer.style.transform).toMatch(/translate\(-700(?:\.\d+)?px, 0px\) scale\(8/);

    // Events that start on the image bubble to the stage's pan handlers.
    pointer(view.image, 'pointerdown', 1, rect.left + 200, rect.top + 150);
    expect(view.image.setPointerCapture).toHaveBeenCalledWith(1);
    expect(view.stage.setPointerCapture).not.toHaveBeenCalled();
    pointer(view.image, 'pointermove', 1, rect.left + 10000, rect.top + 150);
    await tick();
    const fit = Math.min(view.stage.clientWidth / 400, view.stage.clientHeight / 300);
    const maxX = Math.max(0, (400 * fit * 8 - view.stage.clientWidth) / 2);
    expect(view.layer.style.transform).toContain(`translate(${maxX}px, 0px)`);
    pointer(view.image, 'pointerup', 1, rect.left + 2000, rect.top + 150);
    expect(view.image.releasePointerCapture).toHaveBeenCalledExactlyOnceWith(1);
    view.stage.dispatchEvent(new WheelEvent('wheel', { deltaY: -10000, cancelable: true }));
    await expect.element(view.query.getByText('1600%')).toBeVisible();
    await expect.element(view.query.getByRole('button', { name: 'Zoom in' })).toBeDisabled();
    view.stage.dispatchEvent(new WheelEvent('wheel', { deltaY: 10000, cancelable: true }));
    await expect.element(view.query.getByText('25%')).toBeVisible();
    expect(view.layer.style.transform).toBe('translate(0px, 0px) scale(0.25)');
  });

  it('keeps the image as the hit target so the native image context menu works', async () => {
    const view = await mount();
    const rect = view.stage.getBoundingClientRect();
    expect(document.elementFromPoint(rect.left + rect.width / 2, rect.top + rect.height / 2)).toBe(
      view.image
    );
    let menu: MouseEvent | undefined;
    view.image.addEventListener('contextmenu', (event) => (menu = event), { once: true });
    await userEvent.click(view.image, { button: 'right' });
    expect(menu?.isTrusted).toBe(true);
    expect(menu?.target).toBe(view.image);
    expect(menu?.defaultPrevented).toBe(false);
  });

  it.each([
    { button: 2, ctrlKey: false },
    { button: 0, ctrlKey: true }
  ])('leaves native menu presses on the image: %o', async ({ button, ctrlKey }) => {
    const view = await mount();
    view.stage.setPointerCapture = vi.fn();
    view.image.setPointerCapture = vi.fn();
    view.image.dispatchEvent(
      new PointerEvent('pointerdown', {
        bubbles: true,
        pointerId: 1,
        pointerType: 'mouse',
        button,
        ctrlKey
      })
    );
    expect(view.stage.setPointerCapture).not.toHaveBeenCalled();
    expect(view.image.setPointerCapture).not.toHaveBeenCalled();
    const menu = new MouseEvent('contextmenu', {
      bubbles: true,
      cancelable: true,
      button: 2,
      ctrlKey
    });
    view.image.dispatchEvent(menu);
    expect(menu.defaultPrevented).toBe(false);
  });

  it('forgets a touch whose pointer capture ends without pointerup', async () => {
    const view = await mount();
    view.stage.setPointerCapture = vi.fn();
    view.stage.hasPointerCapture = () => false;
    view.image.setPointerCapture = vi.fn();
    view.image.hasPointerCapture = () => false;
    const rect = view.stage.getBoundingClientRect();
    // A long-press image menu can end a touch without pointerup.
    pointer(view.image, 'pointerdown', 1, rect.left + 150, rect.top + 150);
    pointer(view.image, 'lostpointercapture', 1, rect.left + 150, rect.top + 150);
    pointer(view.image, 'pointerdown', 2, rect.left + 200, rect.top + 150);
    pointer(view.image, 'pointermove', 2, rect.left + 300, rect.top + 150);
    await tick();
    await expect.element(view.query.getByText('100%')).toBeVisible();
    pointer(view.image, 'pointerup', 2, rect.left + 300, rect.top + 150);
  });

  it('zooms with a two-pointer pinch and toggles with double-click', async () => {
    const view = await mount();
    view.stage.setPointerCapture = vi.fn();
    view.stage.hasPointerCapture = () => false;
    const rect = view.stage.getBoundingClientRect();
    pointer(view.stage, 'pointerdown', 1, rect.left + 150, rect.top + 150);
    pointer(view.stage, 'pointerdown', 2, rect.left + 250, rect.top + 150);
    pointer(view.stage, 'pointermove', 2, rect.left + 350, rect.top + 150);
    await expect.element(view.query.getByText('200%')).toBeVisible();
    pointer(view.stage, 'pointerup', 1, rect.left + 150, rect.top + 150);
    pointer(view.stage, 'pointerup', 2, rect.left + 350, rect.top + 150);
    view.stage.dispatchEvent(
      new MouseEvent('dblclick', {
        bubbles: true,
        clientX: rect.left + 200,
        clientY: rect.top + 150
      })
    );
    await expect.element(view.query.getByText('100%')).toBeVisible();
  });
});
