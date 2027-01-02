import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { userEvent } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';
import { tick } from 'svelte';
import '../../app.css';
import { q } from '$lib/test-utils';
import type { RoomMember } from '$lib/mentions';
import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
import { RoomMembersStore } from '@chatto/client/room/members';
import { createMemberDirectoryAPI } from '@chatto/client/api/memberDirectory';
import { fakeServer, mockService, receivedRequest } from '@chatto/client/testing/fakeServer';
import { RoomService } from '@chatto/api-types/api/v1/rooms_connect';
import { UserService } from '@chatto/api-types/api/v1/user_service_connect';

import type { TimeFormatSettings } from '$lib/utils/formatTime';

const mocks = vi.hoisted(() => ({
  goto: vi.fn(),
  segmentToServerId: vi.fn((segment: string): string | null => (segment === '-' ? 'origin' : null))
}));

vi.mock('$lib/client', async () => ({
  ...(await import('$lib/test-utils/clientMock')).clientMockDefaults,
  serverRegistry: {
    tryGetStore: () => undefined,
    getServer: (serverId: string) =>
      serverId === 'origin'
        ? { id: 'origin', url: window.location.origin }
        : serverId === 'chatto-run'
          ? { id: 'chatto-run', url: 'https://chat.chatto.run' }
          : undefined,
    get servers() {
      return [
        { id: 'origin', url: window.location.origin },
        { id: 'chatto-run', url: 'https://chat.chatto.run' }
      ];
    }
  }
}));

vi.mock('$app/navigation', () => ({
  pushState: vi.fn(),
  goto: mocks.goto
}));

vi.mock('$lib/navigation', () => ({
  serverIdToSegment: (serverId: string) =>
    serverId === 'origin' ? '-' : serverId === 'chatto-run' ? 'chat.chatto.run' : serverId,
  segmentToServerId: mocks.segmentToServerId
}));

import MessageContent, { renderMarkdown } from './MessageContent.svelte';
import { applyAnimationPreference } from '$lib/dom/motionPreference';

describe('animated message content', () => {
  it.each(['playing', 'paused'])(
    'keeps the SVG timeline %s when room metadata refreshes',
    async (mode) => {
      applyAnimationPreference('enabled');
      const body =
        '```svg rendered\n<svg xmlns="http://www.w3.org/2000/svg" width="200" height="100"><circle cx="10" cy="50" r="8"><animate attributeName="cx" values="10;190;10" dur="60s" repeatCount="indefinite"/></circle></svg>\n```';
      const view = await render(MessageContent, {
        body,
        artifactOwner: {},
        members: [],
        roleHandles: []
      });
      try {
        const currentFrame = () => view.container.querySelector('iframe');
        await expect.poll(() => currentFrame()?.contentDocument?.querySelector('svg')).toBeTruthy();
        const frame = currentFrame()!;
        const svg = frame.contentDocument!.querySelector('svg')!;
        svg.setCurrentTime(12);
        if (mode === 'paused')
          await userEvent.click(view.getByRole('button', { name: 'Pause animation' }));
        const pausedAt = svg.getCurrentTime();
        const markdownRoot = view.container.querySelector('.markdown-html');
        const poster = view.container.querySelector('img');

        // New room snapshots can replace these arrays without changing this body.
        await view.rerender({ members: [member('bob')], roleHandles: ['moderators'] });
        await new Promise(requestAnimationFrame);
        await expect.poll(() => currentFrame()?.contentDocument?.querySelector('svg')).toBeTruthy();
        expect(view.container.querySelector('.markdown-html')).toBe(markdownRoot);
        expect(view.container.querySelector('img')).toBe(poster);
        expect(currentFrame()).toBe(frame);
        expect(frame.contentDocument!.querySelector('svg')).toBe(svg);
        expect(svg.animationsPaused()).toBe(mode === 'paused');
        if (mode === 'paused') expect(svg.getCurrentTime()).toBe(pausedAt);
        else expect(svg.getCurrentTime()).toBeGreaterThanOrEqual(pausedAt);
      } finally {
        await view.unmount();
        applyAnimationPreference('automatic');
      }
    }
  );
});

const channelRoomId = 'R123456789abcde';
const dmRoomId = 'abcdef12345678';
const messageId = 'Eabc123DEF456gh';
const threadRootEventId = 'Ethread12345678';

function renderMessage(
  body: string,
  members: RoomMember[] = [],
  roleHandles: string[] = [],
  viewerLogin?: string
) {
  return render(MessageContent, { props: { body, members, roleHandles, viewerLogin } });
}

const utc24Settings: TimeFormatSettings = {
  get effectiveTimezone() {
    return 'UTC';
  },
  get effectiveHour12() {
    return false;
  }
};
let originalShowPopover: typeof HTMLElement.prototype.showPopover;
let originalHidePopover: typeof HTMLElement.prototype.hidePopover;

function member(login: string): RoomMember {
  return {
    id: `u_${login}`,
    login,
    displayName: login,
    avatarUrl: null,
    presenceStatus: PresenceStatus.OFFLINE
  };
}

function computedColorFor(property: string): string {
  const element = document.createElement('div');
  element.style.color = `var(${property})`;
  document.body.appendChild(element);
  const color = window.getComputedStyle(element).color;
  element.remove();
  return color;
}

function computedBorderColorFor(property: string): string {
  const element = document.createElement('div');
  element.style.borderLeft = `1px solid var(${property})`;
  document.body.appendChild(element);
  const color = window.getComputedStyle(element).borderLeftColor;
  element.remove();
  return color;
}

beforeEach(() => {
  mocks.goto.mockReset();
  mocks.segmentToServerId.mockReset();
  mocks.segmentToServerId.mockImplementation((segment: string) =>
    segment === '-' ? 'origin' : segment === 'chat.chatto.run' ? 'chatto-run' : null
  );
  vi.spyOn(window, 'open').mockImplementation(() => null);
});

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

beforeAll(() => {
  originalShowPopover = HTMLElement.prototype.showPopover;
  originalHidePopover = HTMLElement.prototype.hidePopover;

  HTMLElement.prototype.showPopover = function showPopover() {
    this.setAttribute('popover-open', '');
  };
  HTMLElement.prototype.hidePopover = function hidePopover() {
    this.removeAttribute('popover-open');
  };
});

afterAll(() => {
  HTMLElement.prototype.showPopover = originalShowPopover;
  HTMLElement.prototype.hidePopover = originalHidePopover;
});

describe('renderMarkdown', () => {
  describe('allowed syntax', () => {
    it('renders bold text with **', async () => {
      const html = await renderMarkdown('**bold**');
      expect(html).toContain('<strong>bold</strong>');
    });

    it('renders underlined text with __', async () => {
      const html = await renderMarkdown('__underlined__');
      expect(html).toContain('<u>underlined</u>');
    });

    it('renders italic text with *', async () => {
      const html = await renderMarkdown('*italic*');
      expect(html).toContain('<em>italic</em>');
    });

    it('renders italic text with _', async () => {
      const html = await renderMarkdown('_italic_');
      expect(html).toContain('<em>italic</em>');
    });

    it('renders inline code', async () => {
      const html = await renderMarkdown('`code`');
      expect(html).toContain('<code>code</code>');
    });

    it('renders links', async () => {
      const html = await renderMarkdown('[example](https://example.com)');
      expect(html).toContain('href="https://example.com"');
      expect(html).toContain('>example</a>');
    });

    it('renders blockquotes', async () => {
      const html = await renderMarkdown('> quoted text');
      expect(html).toContain('<blockquote>');
      expect(html).toContain('quoted text');
    });

    it('renders fenced code blocks', async () => {
      const html = await renderMarkdown('```\ncode block\n```');
      expect(html).toContain('<pre');
      expect(html).toContain('<code');
      expect(html).toContain('code block');
    });

    it('converts tabs to spaces in code blocks for consistent rendering', async () => {
      const html = await renderMarkdown('```go\nconst (\n\tFoo = 1\n)\n```');
      // Tabs should be converted to spaces to avoid CSS tab-stop issues with line numbers
      const displayedCode = html.match(/<code[^>]*>(.*?)<\/code>/s)?.[1];
      expect(displayedCode).not.toContain('\t');
      expect(displayedCode).toContain('    Foo');
    });

    it('renders code blocks with language hint', async () => {
      const html = await renderMarkdown('```javascript\nconst x = 1;\n```');
      expect(html).toContain('language-javascript');
    });

    it('converts line breaks to <br>', async () => {
      const html = await renderMarkdown('line1\nline2');
      expect(html).toContain('<br>');
    });

    it('auto-links plain https URLs', async () => {
      const html = await renderMarkdown('Check out https://example.com for more');
      expect(html).toContain('href="https://example.com"');
      expect(html).toContain('>https://example.com</a>');
    });

    it('auto-links plain http URLs', async () => {
      const html = await renderMarkdown('Visit http://example.com today');
      expect(html).toContain('href="http://example.com"');
    });

    it('auto-links URLs with paths and query strings', async () => {
      const html = await renderMarkdown('See https://example.com/path?query=1&foo=bar');
      expect(html).toContain('href="https://example.com/path?query=1&amp;foo=bar"');
    });

    it('applies security attributes to auto-linked URLs', async () => {
      const html = await renderMarkdown('https://example.com');
      expect(html).toContain('target="_blank"');
      expect(html).toContain('rel="noopener noreferrer"');
    });

    it('auto-links www-prefixed bare domains', async () => {
      const html = await renderMarkdown('Visit www.example.com today');
      expect(html).toContain('href="https://www.example.com"');
      expect(html).toContain('>www.example.com</a>');
    });

    it('auto-links www URLs with .dev TLD', async () => {
      const html = await renderMarkdown('Check www.hmans.dev');
      expect(html).toContain('href="https://www.hmans.dev"');
      expect(html).toContain('>www.hmans.dev</a>');
    });

    it('keeps bare domains with .io TLD as plain text', async () => {
      const html = await renderMarkdown('Try app.example.io');
      expect(html).toBe('<p>Try app.example.io</p>\n');
    });

    it('applies security attributes to bare-domain auto-links', async () => {
      const html = await renderMarkdown('www.example.com');
      expect(html).toContain('target="_blank"');
      expect(html).toContain('rel="noopener noreferrer"');
    });

    it('does not add new-window attributes to allow-listed same-origin chat URLs', async () => {
      const href = `${window.location.origin}/chat/-/${channelRoomId}`;
      const html = await renderMarkdown(`[room](${href})`);
      expect(html).toContain(`href="/chat/-/${channelRoomId}"`);
      expect(html).not.toContain('target="_blank"');
      expect(html).not.toContain('rel="noopener noreferrer"');
    });

    it('keeps new-window attributes on non-allow-listed same-origin URLs', async () => {
      const href = `${window.location.origin}/settings`;
      const html = await renderMarkdown(`[settings](${href})`);
      expect(html).toContain(`href="${href}"`);
      expect(html).toContain('target="_blank"');
      expect(html).toContain('rel="noopener noreferrer"');
    });

    it('renders unordered lists', async () => {
      const html = await renderMarkdown('- item 1\n- item 2');
      expect(html).toContain('<ul>');
      expect(html).toContain('<li>');
      expect(html).toContain('item 1');
      expect(html).toContain('item 2');
    });

    it('renders ordered lists', async () => {
      const html = await renderMarkdown('1. first\n2. second');
      expect(html).toContain('<ol>');
      expect(html).toContain('<li>');
      expect(html).toContain('first');
      expect(html).toContain('second');
    });

    it('renders nested lists', async () => {
      const html = await renderMarkdown('- outer\n  - inner');
      expect(html).toContain('<ul>');
      expect(html).toContain('<li>');
      expect(html).toContain('outer');
      expect(html).toContain('inner');
    });

    it('renders ATX headings h1 through h6', async () => {
      for (let level = 1; level <= 6; level++) {
        const hashes = '#'.repeat(level);
        const html = await renderMarkdown(`${hashes} Heading ${level}`);
        expect(html).toContain(`<h${level}>Heading ${level}</h${level}>`);
      }
    });

    it('renders encoded trailing hashes as literal heading text', async () => {
      const html = await renderMarkdown('# test &#35;');
      expect(html).toContain('<h1>test #</h1>');
    });

    it('does not render setext (underline-style) headings', async () => {
      const html = await renderMarkdown('Heading\n===');
      expect(html).not.toContain('<h1');
      expect(html).not.toContain('<h2');
    });
  });

  describe('forbidden syntax (should render as literal text)', () => {
    it('does not render images as img tags', async () => {
      const html = await renderMarkdown('![alt](https://example.com/img.png)');
      // Image syntax is disabled, so no <img> tag should be rendered
      // markdown-it parses this as "!" followed by a link, which is safe
      expect(html).not.toContain('<img');
    });

    it('does not render horizontal rules', async () => {
      const html = await renderMarkdown('---');
      expect(html).not.toContain('<hr');
    });

    it('renders GFM tables', async () => {
      const html = await renderMarkdown('| a | b |\n|---|---|\n| 1 | 2 |');
      expect(html).toContain('<div class="table-scroll" tabindex="0"><table>');
      expect(html).toContain('<th>a</th>');
      expect(html).toContain('<td>1</td>');
    });
  });

  describe('security - link validation', () => {
    it('adds target="_blank" to links', async () => {
      const html = await renderMarkdown('[link](https://example.com)');
      expect(html).toContain('target="_blank"');
    });

    it('adds rel="noopener noreferrer" to links', async () => {
      const html = await renderMarkdown('[link](https://example.com)');
      expect(html).toContain('rel="noopener noreferrer"');
    });

    it('does not create links for javascript: URLs', async () => {
      const html = await renderMarkdown('[click](javascript:alert(1))');
      // markdown-it doesn't parse javascript: as valid link, renders as literal text
      expect(html).not.toContain('href="javascript:');
    });

    it('does not create links for data: URLs', async () => {
      const html = await renderMarkdown('[click](data:text/html,<script>alert(1)</script>)');
      // markdown-it doesn't parse data: as valid link, renders as literal text
      expect(html).not.toContain('href="data:');
    });

    it('allows http:// URLs', async () => {
      const html = await renderMarkdown('[link](http://example.com)');
      expect(html).toContain('href="http://example.com"');
    });

    it('allows https:// URLs', async () => {
      const html = await renderMarkdown('[link](https://example.com)');
      expect(html).toContain('href="https://example.com"');
    });
  });

  describe('security - HTML sanitization', () => {
    it('escapes script tags', async () => {
      const html = await renderMarkdown('<script>alert(1)</script>');
      expect(html).not.toContain('<script>');
      expect(html).toContain('&lt;script&gt;');
    });

    it('escapes img tags with onerror', async () => {
      const html = await renderMarkdown('<img src=x onerror=alert(1)>');
      expect(html).not.toContain('<img');
    });

    it('escapes svg tags', async () => {
      const html = await renderMarkdown('<svg onload=alert(1)>');
      expect(html).not.toContain('<svg');
    });

    it('escapes anchor tags with onclick', async () => {
      const html = await renderMarkdown('<a href="#" onclick="alert(1)">click</a>');
      // HTML is escaped, so no actual <a> tag with onclick is created
      expect(html).not.toContain('<a ');
      expect(html).toContain('&lt;a');
    });
  });
});

describe('MessageContent component', () => {
  it.each([false, true])('leaves Shift=%s context menus to the message owner', async (shiftKey) => {
    const rendered = await renderMessage('[Example **site**](https://example.com/path)');
    await expect.poll(() => q(rendered.container, 'a strong')).toBeTruthy();
    const nestedText = q(rendered.container, 'a strong')!;
    const contextMenu = vi.fn();
    rendered.container.addEventListener('contextmenu', contextMenu);

    const event = new MouseEvent('contextmenu', { bubbles: true, cancelable: true, shiftKey });
    nestedText.dispatchEvent(event);

    expect(event.defaultPrevented).toBe(false);
    expect(contextMenu).toHaveBeenCalledOnce();
  });

  it('does not render encoded non-breaking spaces as tall message content', async () => {
    const body = `Magnets, how\n\ndo they work?\n\n- ONCE\n- TWICE\n- THRICE\n\nA haiku by a professional chef,\n\nthis was\n${'&nbsp;\n'.repeat(500)}`;
    const { container } = await renderMessage(body);

    await expect.poll(() => q(container, '.prose p')).toBeTruthy();
    const content = q(container, '.prose')!;
    expect(content.textContent).not.toContain('&nbsp;');
    expect(content.clientHeight).toBeLessThan(500);
  });

  it('renders markdown content', async () => {
    const { container } = await renderMessage('**bold** and *italic*');

    // Wait for async markdown rendering by polling for the element
    await expect.poll(() => q(container, 'strong')).toBeTruthy();
    await expect.poll(() => q(container, 'em')).toBeTruthy();
  });

  it('renders bold content followed immediately by text', async () => {
    const { container } = await renderMessage('fsdfsd **fsdf**fdsf');

    await expect.poll(() => q(container, 'strong')).toBeTruthy();
    expect(q(container, 'strong')?.textContent).toBe('fsdf');
    expect(container.textContent).toContain('fsdfsd fsdffdsf');
  });

  it('appends an edited marker after inline message text', async () => {
    const { container } = await render(MessageContent, {
      props: {
        body: 'fsdfsd **fsdf**fdsf',
        edited: true
      }
    });

    await expect.poll(() => q(container, 'strong')).toBeTruthy();
    expect(q(container, 'strong')?.textContent).toBe('fsdf');
    const marker = q(container, '.edited-marker')!;
    expect(marker.getAttribute('role')).toBe('img');
    expect(marker.getAttribute('aria-label')).toBe('Edited message');
    expect(marker.getAttribute('title')).toBe('Edited message');
    expect(marker.querySelector('[class~="icon-[uil--pen]"]')).toBeTruthy();
    expect(marker.classList).toContain('align-[-0.09em]');
  });

  it('appends an echoed-to-channel marker after inline message text', async () => {
    const { container } = await render(MessageContent, {
      props: { body: 'Visible in the room', echoedToChannel: true }
    });

    await expect.poll(() => q(container, '.echoed-to-channel-marker')).toBeTruthy();
    const marker = q(container, '.echoed-to-channel-marker')!;
    expect(marker.getAttribute('role')).toBe('img');
    expect(marker.getAttribute('aria-label')).toBe('Also sent to channel');
    expect(marker.getAttribute('title')).toBe('Also sent to channel');
    expect(marker.querySelector('[class~="icon-[uil--megaphone]"]')).toBeTruthy();
    expect(marker.classList).toContain('align-[-0.09em]');
    expect(marker.parentElement?.tagName).toBe('P');
  });

  it('places an echoed-to-channel marker in a trailing paragraph after block content', async () => {
    const { container } = await render(MessageContent, {
      props: { body: '```\ncode\n```', echoedToChannel: true }
    });

    await expect.poll(() => q(container, '.echoed-to-channel-marker')).toBeTruthy();
    const marker = q(container, '.echoed-to-channel-marker')!;
    expect(marker.parentElement?.tagName).toBe('P');
    const frame = marker.parentElement?.previousElementSibling;
    expect(frame?.classList.contains('markdown-code-frame')).toBe(true);
    expect(frame?.querySelector('pre code')?.textContent).toBe('code');
  });

  it('renders message timestamp tokens as localized time elements', async () => {
    const { container } = await render(MessageContent, {
      props: {
        body: 'Call at <t:1745764200:F>',
        timestampSettings: utc24Settings,
        timestampLocale: 'en-US'
      }
    });

    await expect.poll(() => q(container, 'button.message-timestamp')).toBeTruthy();
    const button = q(container, 'button.message-timestamp')!;
    const time = q(container, 'button.message-timestamp time')!;
    expect(button.querySelector('.message-timestamp-icon')).toBeTruthy();
    expect(button.getAttribute('data-timestamp-epoch')).toBe('1745764200');
    expect(button.getAttribute('aria-haspopup')).toBe('dialog');
    expect(button.getAttribute('aria-label')).toBeNull();
    expect(time.getAttribute('datetime')).toBe('2025-04-27T14:30:00.000Z');
    expect(time.textContent).toMatch(/April\s*27,?\s*2025/);
    expect(time.textContent).toContain('14:30');
  });

  it('opens timestamp details from a rendered timestamp', async () => {
    const { container } = await render(MessageContent, {
      props: {
        body: 'Call at <t:1745764200:F>',
        timestampSettings: utc24Settings,
        timestampLocale: 'en-US'
      }
    });

    await expect.poll(() => q(container, 'button.message-timestamp')).toBeTruthy();
    (q(container, 'button.message-timestamp') as HTMLButtonElement).click();

    await expect
      .poll(() => q(container, '[data-testid="message-timestamp-details"]')?.textContent)
      .toContain('Date and time');
    const details = q(container, '[data-testid="message-timestamp-details"]')!;
    expect(details.textContent).toContain('Local');
    expect(details.textContent).toContain('Relative');
    expect(details.textContent).not.toContain('UTC');
    expect(details.textContent).not.toContain('1745764200');
  });

  it('updates the relative timestamp detail while the popover is open', async () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date('2025-04-27T14:28:59Z'));
    const { container } = await render(MessageContent, {
      props: {
        body: 'Call at <t:1745764200:F>',
        timestampSettings: utc24Settings,
        timestampLocale: 'en-US'
      }
    });

    await expect.poll(() => q(container, 'button.message-timestamp')).toBeTruthy();
    // Opening the details must use the current time, even after an idle minute.
    await vi.advanceTimersByTimeAsync(60_000);
    (q(container, 'button.message-timestamp') as HTMLButtonElement).click();

    await expect
      .poll(() => q(container, '[data-testid="message-timestamp-details"]')?.textContent)
      .toContain('in 1 second');

    await vi.advanceTimersByTimeAsync(1000);

    await expect
      .poll(() => q(container, '[data-testid="message-timestamp-details"]')?.textContent)
      .toContain('now');
  });

  it('leaves invalid timestamp tokens literal', async () => {
    const { container } = await render(MessageContent, {
      props: {
        body: 'Call at <t:abc:F> or <t:1745764200:R>',
        timestampSettings: utc24Settings,
        timestampLocale: 'en-US'
      }
    });

    await expect.poll(() => container.textContent).toContain('<t:abc:F>');
    expect(container.textContent).toContain('<t:1745764200:R>');
    expect(q(container, '.message-timestamp')).toBeNull();
  });

  it('does not render timestamp tokens inside code or blockquotes', async () => {
    const { container } = await render(MessageContent, {
      props: {
        body: '`<t:1745764200:F>`\n\n> <t:1745764200:F>',
        timestampSettings: utc24Settings,
        timestampLocale: 'en-US'
      }
    });

    await expect.poll(() => q(container, 'code')).toBeTruthy();
    expect(q(container, '.message-timestamp')).toBeNull();
    expect(container.textContent).toContain('<t:1745764200:F>');
  });

  it('does not render timestamp tokens inside links', async () => {
    const { container } = await render(MessageContent, {
      props: {
        body: '[<t:1745764200:F>](https://example.com)',
        timestampSettings: utc24Settings,
        timestampLocale: 'en-US'
      }
    });

    await expect.poll(() => q(container, 'a')).toBeTruthy();
    expect(q(container, '.message-timestamp')).toBeNull();
    expect(q(container, 'a')?.textContent).toContain('<t:1745764200:F>');
  });

  it('applies prose classes for typography', async () => {
    const { container } = await renderMessage('Hello world');

    const wrapper = q(container, '.prose');
    await expect.element(wrapper).toBeInTheDocument();
  });

  it('sizes each ordered-list marker column to its widest marker', async () => {
    const shortList = '1. Short item 1\n2. Short item 2';
    const longList = Array.from(
      { length: 12 },
      (_, index) => `${index + 1}. Long item ${index + 1}`
    ).join('\n');
    const startedList = '9. Started item 9\n10. Started item 10';
    const body = `${shortList}\n\nBetween lists\n\n${longList}\n\nAnother break\n\n${startedList}`;
    const { container } = await renderMessage(body);

    await expect.poll(() => container.querySelectorAll('ol').length).toBe(3);
    const [short, long, started] = Array.from(container.querySelectorAll('ol'));
    const longItems = Array.from(long!.querySelectorAll(':scope > li'));
    const startedItems = Array.from(started!.querySelectorAll(':scope > li'));

    const textLeft = (element: Element) => {
      const content = element.querySelector(':scope > .list-item-content, :scope > p');
      if (!content) throw new Error('Expected content in the list item');
      return content.getBoundingClientRect().left;
    };

    expect(textLeft(longItems[0]!)).toBeCloseTo(textLeft(longItems[9]!), 0);
    expect(textLeft(longItems[0]!)).toBeGreaterThan(textLeft(short!.querySelector('li')!));
    expect(textLeft(startedItems[0]!)).toBeCloseTo(textLeft(startedItems[1]!), 0);
    expect(textLeft(startedItems[0]!)).toBeGreaterThan(textLeft(short!.querySelector('li')!));
  });

  it('aligns RTL ordered-list markers toward their content without start padding', async () => {
    const { container } = await renderMessage('1. العنصر الأول\n2. العنصر الثاني');

    await expect.poll(() => q(container, 'ol')).toBeTruthy();
    const list = q(container, 'ol')!;
    const item = q(list, 'li')!;

    expect(window.getComputedStyle(list).paddingInlineStart).toBe('0px');
    expect(window.getComputedStyle(item, '::before').textAlign).toBe('end');
  });

  it('isolates inline code as LTR within RTL prose', async () => {
    const { container } = await renderMessage('مرحبا `const direction = "ltr";`');

    await expect.poll(() => q(container, 'code')).toBeTruthy();
    const styles = window.getComputedStyle(q(container, 'code')!);

    expect(styles.direction).toBe('ltr');
    expect(styles.unicodeBidi).toBe('isolate');
  });

  it('keeps inline code flowing with ordered-list item text', async () => {
    const { container } = await renderMessage(
      '1. Connect to `/api/realtime` using `chatto.realtime.v1` protobuf frames for live updates.'
    );

    await expect.poll(() => container.querySelectorAll('ol code').length).toBe(2);
    const content = q(container, 'ol > li > .list-item-content')!;
    const codes = Array.from(content.querySelectorAll('code'));

    expect(window.getComputedStyle(codes[0]!).display).toBe('inline');
    expect(codes[0]!.getBoundingClientRect().width).toBeLessThan(
      content.getBoundingClientRect().width
    );
    expect(codes[1]!.getBoundingClientRect().width).toBeLessThan(
      content.getBoundingClientRect().width
    );
  });

  it('styles blockquotes as distinct quote blocks', async () => {
    const { container } = await renderMessage('> quoted text\n>\n> second line');

    await expect.poll(() => q(container, 'blockquote')).toBeTruthy();

    const blockquote = q(container, 'blockquote')!;
    const styles = window.getComputedStyle(blockquote);
    expect(styles.borderLeftColor).not.toBe(computedBorderColorFor('--color-border'));
    expect(styles.backgroundImage).toBe('none');
    expect(styles.color).not.toBe(computedColorFor('--color-muted'));
  });

  it('shows an inset focus indicator on keyboard-scrollable tables', async () => {
    const { container } = await renderMessage(
      '| Name | Role | Location |\n| --- | --- | --- |\n| Ada Lovelace | Administrator | London, United Kingdom |'
    );

    await expect.poll(() => q(container, '.table-scroll')).toBeTruthy();
    const wrapper = q(container, '.prose')!;
    const scroller = q(container, '.table-scroll')!;
    wrapper.setAttribute('style', 'width: 240px');
    await expect.poll(() => scroller.scrollWidth).toBeGreaterThan(scroller.clientWidth);
    await userEvent.tab();

    expect(document.activeElement).toBe(scroller);
    expect(window.getComputedStyle(scroller).overflowX).toBe('auto');
    expect(window.getComputedStyle(scroller).outlineStyle).toBe('solid');
    expect(window.getComputedStyle(scroller).outlineOffset).toBe('-2px');
  });

  it('renders links with security attributes', async () => {
    const { container } = await renderMessage('[link](https://example.com)');

    // Wait for async markdown rendering by polling for the element
    await expect.poll(() => q(container, 'a')).toBeTruthy();
    const link = q(container, 'a')!;
    expect(link.getAttribute('target')).toBe('_blank');
    expect(link.getAttribute('rel')).toBe('noopener noreferrer');
  });

  it('navigates allow-listed room links in the current tab', async () => {
    const href = `${window.location.origin}/chat/-/${channelRoomId}`;
    const { container } = await renderMessage(`[room](${href})`);

    await expect.poll(() => q(container, 'a')).toBeTruthy();
    q(container, 'a')!.click();

    expect(mocks.goto).toHaveBeenCalledWith(`/chat/-/${channelRoomId}`);
    expect(window.open).not.toHaveBeenCalled();
  });

  it('navigates allow-listed DM room links in the current tab', async () => {
    const href = `${window.location.origin}/chat/-/${dmRoomId}`;
    const { container } = await renderMessage(`[dm](${href})`);

    await expect.poll(() => q(container, 'a')).toBeTruthy();
    q(container, 'a')!.click();

    expect(mocks.goto).toHaveBeenCalledWith(`/chat/-/${dmRoomId}`);
    expect(window.open).not.toHaveBeenCalled();
  });

  it('navigates allow-listed thread links in the current tab', async () => {
    const href = `${window.location.origin}/chat/-/${channelRoomId}/${threadRootEventId}`;
    const { container } = await renderMessage(`[thread](${href})`);

    await expect.poll(() => q(container, 'a')).toBeTruthy();
    q(container, 'a')!.click();

    expect(mocks.goto).toHaveBeenCalledWith(`/chat/-/${channelRoomId}/${threadRootEventId}`);
    expect(window.open).not.toHaveBeenCalled();
  });

  it('navigates allow-listed message links through the message resolver route', async () => {
    const href = `${window.location.origin}/chat/-/${channelRoomId}/m/${messageId}`;
    const { container } = await renderMessage(`[message](${href})`);

    await expect.poll(() => q(container, 'a')).toBeTruthy();
    q(container, 'a')!.click();

    expect(mocks.goto).toHaveBeenCalledWith(`/chat/-/${channelRoomId}/m/${messageId}`);
    expect(window.open).not.toHaveBeenCalled();
  });

  it('navigates registered external Chatto message URLs in the current tab', async () => {
    const href = `https://chat.chatto.run/chat/-/${channelRoomId}/m/${messageId}`;
    const { container } = await renderMessage(`[message](${href})`);

    await expect.poll(() => q(container, 'a')).toBeTruthy();
    q(container, 'a')!.click();

    expect(mocks.goto).toHaveBeenCalledWith(
      `/chat/chat.chatto.run/${channelRoomId}/m/${messageId}`
    );
    expect(window.open).not.toHaveBeenCalled();
  });

  it.each(['/settings', 'https://example.com/docs'])(
    'leaves non-Chatto navigation to the browser for %s',
    async (url) => {
      const href = new URL(url, window.location.origin).href;
      const { container } = await renderMessage(`[external](${href})`);

      await expect.poll(() => q(container, 'a')).toBeTruthy();
      const anchor = q(container, 'a') as HTMLAnchorElement;
      let prevented: boolean | undefined;
      document.addEventListener(
        'click',
        (event) => {
          prevented = event.defaultPrevented;
          event.preventDefault();
        },
        { once: true }
      );
      anchor.click();

      expect(prevented).toBe(false);
      expect(anchor.href).toBe(href);
      expect(anchor.target).toBe('_blank');
      expect(mocks.goto).not.toHaveBeenCalled();
      expect(window.open).not.toHaveBeenCalled();
    }
  );

  it('shows unlabelled SVG as source until Render is selected', async () => {
    const svg =
      '<svg xmlns="http://www.w3.org/2000/svg" width="20" height="20"><circle cx="10" cy="10" r="8"/></svg>';
    const view = await render(MessageContent, {
      body: '```\n' + svg + '\n```',
      members: [],
      roleHandles: []
    });
    const frame = () => view.container.querySelector('[data-artifact="svg"]');
    await expect.poll(() => frame()?.querySelector('pre')?.dataset.copySource).toBe(svg + '\n');
    expect(frame()?.querySelector('img')).toBeNull();
    frame()?.querySelector<HTMLButtonElement>('[data-code-tab="render"]')?.click();
    await expect.poll(() => frame()?.querySelector('img')?.naturalWidth).toBeGreaterThan(0);
  });

  it('renders fenced code blocks with highlighted markup and hides raw fences', async () => {
    const { container } = await renderMessage('```javascript\nconst x = 1;\n```');

    await expect.poll(() => q(container, 'pre.hljs')).toBeTruthy();

    const pre = q(container, 'pre.hljs')!;
    const code = q(container, 'pre.hljs code.language-javascript')!;
    expect(pre.getAttribute('data-language')).toBe('javascript');
    expect(code.textContent).toContain('const x = 1;');
    expect(container.textContent).not.toContain('```javascript');
  });

  it('keeps long fenced code blocks scrollable inside the code element', async () => {
    const longLine = `const result = ${'veryLongVariableName + '.repeat(20)}"end"`;
    const { container } = await renderMessage(`\`\`\`javascript\n${longLine}\n\`\`\``);

    await expect.poll(() => q(container, 'pre.hljs code.language-javascript')).toBeTruthy();

    const pre = q(container, 'pre.hljs')!;
    const code = q(container, 'pre.hljs code.language-javascript')!;
    expect(pre.getAttribute('data-language')).toBe('javascript');
    expect(code.textContent).toContain(longLine);
    expect(container.textContent).not.toContain('```javascript');
    expect(window.getComputedStyle(pre).overflowX).toBe('hidden');
    expect(window.getComputedStyle(code).overflowX).toBe('auto');
  });

  it('renders a highlighted code block after leading text', async () => {
    const { container } = await renderMessage(
      'Check this out:\n```javascript\nconsole.log("hello");\n```'
    );

    await expect.poll(() => q(container, 'pre.hljs')).toBeTruthy();
    expect(container.textContent).toContain('Check this out:');
    expect(q(container, 'pre.hljs code.language-javascript')?.textContent).toContain(
      'console.log("hello");'
    );
  });

  describe('mention wiring', () => {
    it('keeps the mention badge through an unchanged profile refresh', async () => {
      const rooms = mockService(RoomService);
      const users = mockService(UserService);
      rooms.listMembers.mockReturnValue({
        userIds: ['alice'],
        page: { hasMore: false, totalCount: 1n }
      });
      users.batchGetUsers.mockReturnValue({
        users: [{ user: { id: 'alice', login: 'alice', displayName: 'Alice Smith' } }]
      });
      const api = createMemberDirectoryAPI(
        fakeServer((router) => {
          router.service(RoomService, rooms);
          router.service(UserService, users);
        })
      );
      const mentionStore = new RoomMembersStore('room', api);
      const { container } = await render(MessageContent, { body: 'Hello @alice!', mentionStore });
      await expect.poll(() => q(container, '.mention')?.textContent).toBe('@Alice Smith');
      const profiles = await api.batchGetUsers(['alice']);
      // Hold any redundant read open so a transient fallback cannot pass unnoticed.
      rooms.listMembers.mockImplementation(() => new Promise(() => {}));
      mentionStore.updateUsers(profiles);
      await tick();
      expect(q(container, '.mention')?.textContent).toBe('@Alice Smith');
      expect(rooms.listMembers).toHaveBeenCalledTimes(1);
      mentionStore.dispose();
    });

    it('loads only visible handles with the directory closed and shares them across content', async () => {
      const rooms = mockService(RoomService);
      const users = mockService(UserService);
      rooms.listMembers.mockReturnValue({
        userIds: ['alice'],
        page: { hasMore: false, totalCount: 1n }
      });
      users.batchGetUsers.mockReturnValue({
        users: [{ user: { id: 'alice', login: 'alice', displayName: 'Alice Smith' } }]
      });
      const api = createMemberDirectoryAPI(
        fakeServer((router) => {
          router.service(RoomService, rooms);
          router.service(UserService, users);
        })
      );
      const mentionStore = new RoomMembersStore('room', api);
      const onMentionClick = vi.fn();
      const first = await render(MessageContent, {
        body: 'Hello @alice!',
        mentionStore,
        viewerLogin: 'alice',
        onMentionClick
      });
      const second = await render(MessageContent, { body: 'Thread reply to @ALICE', mentionStore });
      await expect
        .poll(() => q(first.container, '.mention-self')?.textContent)
        .toBe('@Alice Smith');
      await expect.poll(() => q(second.container, '.mention')?.textContent).toBe('@Alice Smith');
      expect(rooms.listMembers).toHaveBeenCalledTimes(1);
      expect(receivedRequest(rooms.listMembers)).toMatchObject({ roomId: 'room', search: 'alice' });
      expect(mentionStore.hasRequestedList).toBe(false);
      expect(mentionStore.members).toEqual([]);
      q(first.container, '.mention')!.dispatchEvent(new MouseEvent('click', { bubbles: true }));
      expect(onMentionClick).toHaveBeenCalledWith('alice', expect.any(HTMLElement));
      await first.rerender({ body: '`@alice` @all', mentionStore, roleHandles: [] });
      await expect.poll(() => q(first.container, '.mention-broadcast')?.textContent).toBe('@all');
      expect(rooms.listMembers).toHaveBeenCalledTimes(1);
      await second.unmount();
      await expect.poll(() => mentionStore.mentionMembers).toEqual([]);
      mentionStore.dispose();
    });
    // resolveRenderedMentions itself is exhaustively tested in
    // $lib/mentions.svelte.test.ts. These tests assert that MessageContent renders
    // mention candidates and resolves them, i.e. that the mention class shows up
    // in the rendered DOM when a matching member is present.
    it('keeps a member handle in a web link as literal text', async () => {
      const url = 'https://social.5f9.de/@alice/123';
      const { container } = await renderMessage(`Zum Thema ${url}`, [
        { ...member('alice'), displayName: 'Alice Smith' }
      ]);
      await expect.poll(() => q(container, '.url-link')?.textContent?.trim()).toBe(url);
      expect(q(container, '.url-link')?.getAttribute('data-content-href')).toBe(url);
      expect(q(container, 'span.mention')).toBeNull();
    });

    it('wraps a known @mention in span.mention when members include the login', async () => {
      const { container } = await renderMessage('Hello @alice!', [member('alice')]);
      await expect.poll(() => q(container, 'span.mention')).toBeTruthy();
      const span = q(container, 'span.mention')!;
      expect(span.textContent).toBe('@alice');
      expect(span.getAttribute('data-user-id')).toBe('u_alice');
    });

    it('shows a member display name without changing the mention target', async () => {
      const { container } = await renderMessage('Hello @alice!', [
        { ...member('alice'), displayName: 'Alice Smith' }
      ]);
      await expect.poll(() => q(container, 'span.mention')?.textContent).toBe('@Alice Smith');
      const span = q(container, 'span.mention')!;
      expect(span.getAttribute('data-user-id')).toBe('u_alice');
      expect(span.getAttribute('dir')).toBe('auto');
    });

    it('updates a mention when members arrive and when their profile changes', async () => {
      const rendered = await render(MessageContent, {
        props: { body: 'Hello @alice!', members: [] }
      });
      await expect.poll(() => rendered.container.textContent).toContain('Hello @alice!');
      expect(q(rendered.container, 'span.mention')).toBeNull();

      await rendered.rerender({
        body: 'Hello @alice!',
        members: [{ ...member('alice'), displayName: 'Alice Smith' }]
      });
      await expect
        .poll(() => q(rendered.container, 'span.mention')?.textContent)
        .toBe('@Alice Smith');

      await rendered.rerender({
        body: 'Hello @alice!',
        members: [{ ...member('alice'), displayName: 'Alice Jones' }]
      });
      await expect
        .poll(() => q(rendered.container, 'span.mention')?.textContent)
        .toBe('@Alice Jones');
    });

    it('opens the target user menu callback when a mention is clicked', async () => {
      const onMentionClick = vi.fn();
      const { container } = await render(MessageContent, {
        props: { body: 'Hello @alice!', members: [member('alice')], onMentionClick }
      });
      await expect.poll(() => q(container, 'span.mention')).toBeTruthy();

      q(container, 'span.mention')!.dispatchEvent(new MouseEvent('click', { bubbles: true }));

      expect(onMentionClick).toHaveBeenCalledWith('u_alice', expect.any(HTMLElement));
    });

    it('uses the supplied viewer identity for self-mention highlighting', async () => {
      const { container } = await renderMessage('Hello @alice!', [member('alice')], [], 'alice');
      await expect.poll(() => q(container, 'span.mention-self')).toBeTruthy();
    });

    it('does not wrap an @mention when no member matches', async () => {
      const { container } = await renderMessage('Hello @nobody!', [member('alice')]);
      // Wait for markdown to render so we know the prose pass completed
      await expect.poll(() => q(container, '.prose')).toBeTruthy();
      expect(q(container, 'span.mention')).toBeNull();
    });

    it('does not wrap an @mention inside escaped-backtick inline code', async () => {
      const { container } = await renderMessage('\\`@alice\\`', [member('alice')]);
      await expect.poll(() => q(container, 'code')).toBeTruthy();
      expect(q(container, 'span.mention')).toBeNull();
    });

    it('does not wrap an @mention split by markdown formatting', async () => {
      const { container } = await renderMessage('@*alice*', [member('alice')]);
      await expect.poll(() => q(container, 'em')).toBeTruthy();
      expect(q(container, 'span.mention')).toBeNull();
    });

    it('wraps an @mention immediately after escaped-backtick inline code', async () => {
      const { container } = await renderMessage('\\`cmd\\`@alice', [member('alice')]);
      await expect.poll(() => q(container, 'span.mention')).toBeTruthy();
      expect(q(container, 'code')?.textContent).toContain('cmd');
      expect(q(container, 'span.mention')?.textContent).toBe('@alice');
    });

    it('wraps a known role mention when role handles include the name', async () => {
      const { container } = await renderMessage('Hello @admin!', [], ['admin']);
      await expect.poll(() => q(container, 'span.mention-role')).toBeTruthy();
      const span = q(container, 'span.mention-role')!;
      expect(span.textContent).toBe('@admin');
      expect(span.getAttribute('data-role-name')).toBe('admin');
    });
  });
});

it('hands explicit mailto links to the browser mail handler', async () => {
  const href = 'mailto:foo@bar.com';
  const { container } = await renderMessage(href);
  await expect.poll(() => container.querySelector('a')?.getAttribute('href')).toBe(href);
  const anchor = container.querySelector('a')!;
  expect(anchor.hasAttribute('target')).toBe(false);
  let preventedByMessage = true;
  const intercept = (event: MouseEvent) => {
    preventedByMessage = event.defaultPrevented;
    event.preventDefault(); // Avoid launching a mail application during the test.
  };
  document.addEventListener('click', intercept, { once: true });
  await userEvent.click(anchor);
  expect(preventedByMessage).toBe(false);
  expect(window.open).not.toHaveBeenCalled();
});

describe('custom emoji in message prose', () => {
  function expectSelectable(image: HTMLImageElement) {
    expect(image.draggable).toBe(false);
    expect(getComputedStyle(image).pointerEvents).toBe('none');
    image.scrollIntoView({ block: 'center' });
    const { left, top, width, height } = image.getBoundingClientRect();
    for (const fraction of [0.05, 0.5, 0.95]) {
      const target = document.elementFromPoint(left + width / 2, top + height * fraction);
      expect(target).toBe(image.parentElement);
      expect(getComputedStyle(target!).cursor).toBe('text');
    }
  }

  it('keeps emoji in shared previews at the surrounding text size', async () => {
    const { container } = await render(MessageContent, { body: ':wave:' });
    await expect.poll(() => container.textContent?.trim()).toBe('👋');
    expect(container.querySelector('.message-emoji, .emoji-only, .message-prose')).toBeNull();
  });
  it.each([
    ['👨‍👩‍👧‍👦 🇩🇪 1️⃣ 👍🏾 :wave: 😀😀😀😀', 9, true],
    ['😀'.repeat(10), 10, false],
    ['Hi :wave: 💩', 2, false],
    ['1 😀', 1, false],
    ['`:wave:` 😀', 1, false],
    ['😀 :missing:', 1, false],
    ['😀\n\n:wave:', 2, true]
  ] as const)('sizes %s by its visible emoji count', async (body, count, large) => {
    const { container } = await render(MessageContent, {
      body,
      edited: true,
      messageEmojiSizes: true
    });
    await expect.poll(() => container.querySelectorAll('.message-emoji').length).toBe(count);
    const glyph = container.querySelector('.message-emoji')!;
    const font = parseFloat(getComputedStyle(glyph).fontSize);
    expect(font).toBeCloseTo(large ? 38.4 : 17.6, 1);
  });

  it('updates mounted messages, respects motion settings and keeps the original fallback', async () => {
    const { CustomEmoji } = await import('@chatto/api-types/api/v1/custom_emojis_pb');
    const { userPreferences } = await import('$lib/state/userPreferences.svelte');
    const motion = vi.spyOn(userPreferences, 'reducedMotion', 'get').mockReturnValue(false);
    // Keep requests in the browser fixture and load a real one-pixel image.
    const src = Object.getOwnPropertyDescriptor(HTMLImageElement.prototype, 'src')!;
    const set = vi.spyOn(HTMLImageElement.prototype, 'src', 'set').mockImplementation(function (
      this: HTMLImageElement,
      url: string
    ) {
      this.dataset.request = url;
      src.set!.call(this, 'data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw==');
    });
    const source = (imageUrl: string) => ({
      connection: { connectBaseUrl: window.location.origin + '/api/connect' },
      customEmojis: {
        byName: new Map([
          [
            'mycat',
            new CustomEmoji({
              display: { name: 'MyCat', imageUrl, stillUrl: '/assets/emoji/id/still' }
            })
          ]
        ])
      }
    });
    const view = await render(MessageContent, {
      messageEmojiSizes: true,
      body: '**:mYcAt:** `:mycat:` :absent: :wave:',
      emojiSource: null
    });
    const image = () => view.container.querySelector('strong img') as HTMLImageElement | null;
    try {
      await expect.poll(() => view.container.querySelector('strong')?.textContent).toBe(':mYcAt:');
      const strong = view.container.querySelector('strong');
      await view.rerender({ emojiSource: source('/assets/emoji/id/first') });
      await expect.poll(() => image()?.naturalWidth).toBe(1);
      expect(image()?.alt).toBe('');
      expect(image()?.parentElement?.title).toBe(':MyCat:');
      expect(strong?.textContent).toBe(':mYcAt:');
      expect(image()?.dataset.request).toBe(window.location.origin + '/assets/emoji/id/first');
      expect(view.container.querySelector('code')?.textContent).toBe(':mycat:');
      expect(view.container.textContent).toContain(':absent: 👋');
      expect(view.container.querySelector('strong')).toBe(strong);
      const old = image()!;
      await view.rerender({ emojiSource: source('/assets/emoji/id/second') });
      old.dispatchEvent(new Event('error'));
      expect(image()?.dataset.request).toContain('/assets/emoji/id/second');
      motion.mockReturnValue(true);
      await view.rerender({ emojiSource: source('/assets/emoji/id/second') });
      expect(image()?.dataset.request).toContain('/assets/emoji/id/still');
      image()!.dispatchEvent(new Event('error'));
      expect(strong?.querySelector('[title]')).toBeNull();
      expect(strong?.textContent).toBe(':mYcAt:');
      motion.mockReturnValue(false);
      await view.rerender({
        emojiSource: source('http://internal.example/assets/emoji/id/proxied')
      });
      expect(image()?.dataset.request).toBe(window.location.origin + '/assets/emoji/id/proxied');
      await view.rerender({ emojiSource: source('https://unrelated.example/not-an-emoji') });
      expect(image()).toBeNull();
      await view.rerender({ emojiSource: source('/assets/emoji/id/new') });
      expect(image()).toBeTruthy();
      await view.rerender({ emojiSource: null });
      expect(strong?.querySelector('[title]')).toBeNull();
      expect(strong?.textContent).toBe(':mYcAt:');
      await view.rerender({ body: '💩 :MyCat:', emojiSource: source('/assets/emoji/id/first') });
      const custom = () =>
        view.container.querySelector<HTMLImageElement>('[data-custom-emoji] img');
      await expect.poll(() => custom()?.width).toBe(48);
      expectSelectable(custom()!);
      custom()?.dispatchEvent(new Event('error'));
      expect(view.container.textContent).toContain(':MyCat:');
      expect(getComputedStyle(view.container.querySelector('.message-emoji')!).fontSize).toBe(
        '17.6px'
      );
      await view.rerender({ body: 'Hi :MyCat:', emojiSource: source('/assets/emoji/id/next') });
      await expect.poll(() => custom()?.width).toBe(22);
      expectSelectable(custom()!);
      const selection = window.getSelection()!;
      try {
        selection.selectAllChildren(custom()!.closest('p')!);
        expect(selection.toString()).toBe('Hi :MyCat:');
        selection.selectAllChildren(custom()!.parentElement!);
        expect(selection.toString()).toBe(':MyCat:');
      } finally {
        selection.removeAllRanges();
      }
      await view.rerender({ body: '[:MyCat:](https://example.com)' });
      await expect.poll(() => custom()?.closest('a')).toBeTruthy();
      expect(getComputedStyle(custom()!).cursor).not.toBe('text');
      expect(getComputedStyle(custom()!).pointerEvents).toBe('auto');
    } finally {
      await view.unmount();
      set.mockRestore();
      motion.mockRestore();
    }
  });
});
