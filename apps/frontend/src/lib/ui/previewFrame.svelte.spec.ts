import '../../app.css';
import { afterEach, describe, expect, it } from 'vitest';

describe('preview frame', () => {
  afterEach(() => {
    document.body.replaceChildren();
    delete document.documentElement.dataset.theme;
  });

  function renderFrame(className: string) {
    const frame = document.createElement('div');
    frame.className = className;
    const content = document.createElement('div');
    content.className = 'preview-content';
    frame.append(content);
    document.body.append(frame);
    return { frame: getComputedStyle(frame), content: getComputedStyle(content) };
  }

  it.each(['light', 'dark'])('is a flat filled rim around the content (%s)', (theme) => {
    document.documentElement.dataset.theme = theme;
    const { frame, content } = renderFrame('preview-frame');
    expect(frame.borderTopWidth).toBe('1px');
    expect(frame.borderTopColor).toBe('rgba(0, 0, 0, 0)');
    expect(frame.paddingTop).toBe('4px');
    expect(frame.backgroundColor).not.toBe(content.backgroundColor);
    for (const style of [frame, content]) {
      expect(style.backgroundImage).toBe('none');
      expect(style.boxShadow).toBe('none');
    }
  });

  it('keeps the elevation of floating menus', () => {
    expect(renderFrame('menu').frame.boxShadow).not.toBe('none');
  });
});
