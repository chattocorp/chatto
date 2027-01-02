import '../../../app.css';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { loadLocaleMessages } from '$lib/i18n/messages';
import AvatarEditor from './AvatarEditor.svelte';

beforeAll(() => loadLocaleMessages('en-GB'));

describe('AvatarEditor', () => {
  it.each([296, 366, 600])('keeps all controls inside a panel of %i px', async (width) => {
    const { container } = await render(AvatarEditor, {
      props: {
        user: {
          id: 'user-1',
          login: 'alice',
          displayName: 'Alice',
          avatarUrl: 'data:image/gif;base64,R0lGODlhAQABAAAAACwAAAAAAQABAAA='
        },
        onupload: vi.fn(),
        ondelete: vi.fn()
      }
    });
    container.style.width = `${width}px`;

    const buttons = [...container.querySelectorAll('button')];
    expect(buttons).toHaveLength(2);
    const right = container.getBoundingClientRect().right;
    for (const element of [...buttons, container.querySelector('p')!]) {
      expect(element.getBoundingClientRect().right).toBeLessThanOrEqual(right);
    }
  });
});
