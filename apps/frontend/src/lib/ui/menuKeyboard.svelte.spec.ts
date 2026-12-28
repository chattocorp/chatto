import { expect, it } from 'vitest';
import { menuKeyboard } from './menuKeyboard';

const nextFrame = () => new Promise((resolve) => requestAnimationFrame(resolve));

it('keeps the focus that the user moved before lazy content attached', async ({
  onTestFinished
}) => {
  const panel = document.createElement('div');
  panel.dataset.submenu = '';
  const back = panel.appendChild(document.createElement('button'));
  const content = panel.appendChild(document.createElement('div'));
  const choice = content.appendChild(document.createElement('button'));
  document.body.append(panel);
  const cleanups = [menuKeyboard(panel)];
  onTestFinished(() => {
    for (const cleanup of cleanups) cleanup();
    panel.remove();
  });
  await nextFrame();
  expect(document.activeElement).toBe(back);

  cleanups.push(menuKeyboard(content));
  back.dispatchEvent(new KeyboardEvent('keydown', { key: 'End', bubbles: true }));
  expect(document.activeElement).toBe(choice);
  await nextFrame();
  expect(document.activeElement).toBe(choice);
});

it('focuses the first command when the focus is outside the menu', async ({ onTestFinished }) => {
  const panel = document.createElement('div');
  const first = panel.appendChild(document.createElement('button'));
  panel.append(document.createElement('button'));
  document.body.append(panel);
  const cleanup = menuKeyboard(panel);
  onTestFinished(() => {
    cleanup();
    panel.remove();
  });
  await nextFrame();
  expect(document.activeElement).toBe(first);
});
