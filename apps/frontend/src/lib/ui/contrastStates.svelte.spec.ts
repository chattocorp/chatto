import '../../app.css';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { applyContrastAge, defaultContrastAge } from '$lib/state/userPreferences.svelte';

const edges = [
  ['btn-secondary', 'borderTopColor'],
  ['segmented-selection', 'outlineColor'],
  ['chat-input-surface', 'outlineColor']
] as const;

function color(className: string, property: 'borderTopColor' | 'outlineColor' | 'backgroundColor') {
  const element = document.createElement('div');
  // Measure the final colour, not a frame of the palette transition.
  element.style.transition = 'none';
  element.className = className;
  document.body.append(element);
  const context = document.createElement('canvas').getContext('2d', { willReadFrequently: true })!;
  context.fillStyle = getComputedStyle(element)[property];
  context.fillRect(0, 0, 1, 1);
  element.remove();
  return Array.from(context.getImageData(0, 0, 1, 1).data);
}

describe('controls at high contrast', () => {
  beforeEach(() => {
    document.documentElement.dataset.motion = 'reduced';
  });

  afterEach(() => {
    applyContrastAge(defaultContrastAge);
    delete document.documentElement.dataset.motion;
    delete document.documentElement.dataset.theme;
  });

  it.each(edges)('keeps %s without an edge at the default contrast', (className, property) => {
    applyContrastAge(defaultContrastAge);
    expect(color(className, property)[3]).toBe(0);
  });

  it.each(edges)('gives %s a clear edge at maximum contrast', async (className, property) => {
    for (const [theme, channel] of [
      ['light', 0],
      ['dark', 255]
    ] as const) {
      document.documentElement.dataset.theme = theme;
      applyContrastAge(40);
      await expect.poll(() => color(className, property)).toEqual([channel, channel, channel, 255]);
    }
  });

  it('fills hovered and selected rows at every contrast', async () => {
    for (const theme of ['light', 'dark']) {
      document.documentElement.dataset.theme = theme;
      applyContrastAge(defaultContrastAge);
      await expect
        .poll(() => color('menu-item-active', 'backgroundColor'))
        .toEqual(color('bg-surface', 'backgroundColor'));
      applyContrastAge(40);
      await expect
        .poll(() => {
          const [row] = color('menu-item-active', 'backgroundColor');
          const [pane] = color('bg-background', 'backgroundColor');
          return Math.abs(row - pane);
        })
        .toBeGreaterThan(20);
    }
  });
});
