import { describe, expect, it } from 'vitest';
import { isPlainClick } from './isPlainClick';

describe('isPlainClick', () => {
  type Click = Parameters<typeof isPlainClick>[0];

  function click(overrides: Partial<Click> = {}): Click {
    return {
      defaultPrevented: false,
      button: 0,
      metaKey: false,
      ctrlKey: false,
      shiftKey: false,
      altKey: false,
      ...overrides
    };
  }

  it('accepts a primary click with no modifiers', () => {
    expect(isPlainClick(click())).toBe(true);
  });

  it.each([
    { defaultPrevented: true },
    { button: 1 },
    { button: 2 },
    { metaKey: true },
    { ctrlKey: true },
    { shiftKey: true },
    { altKey: true }
  ])('rejects a click with %j', (overrides) => {
    expect(isPlainClick(click(overrides))).toBe(false);
  });
});
