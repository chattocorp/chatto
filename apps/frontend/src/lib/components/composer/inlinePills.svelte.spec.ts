import { describe, expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { userEvent } from 'vitest/browser';
import TipTapEditor from './TipTapEditor.svelte';
import MarkdownEditor from './MarkdownEditor.svelte';
import type { ComposerEditorApi } from './editorTypes';
import '../../../app.css';

const token = '<t:1745764200:F>';
const isoTime = '2025-04-27T14:30:00.000Z';

async function renderEditor(Editor: typeof TipTapEditor | typeof MarkdownEditor) {
  let api: ComposerEditorApi | undefined;
  const { container } = await render(Editor, { onReady: (ready) => (api = ready) });
  await vi.waitFor(() => expect(api).toBeDefined());
  return { api: api!, container };
}

function timestampPill(container: HTMLElement) {
  return container.querySelector<HTMLElement>('.composer-pill-preview .message-timestamp');
}

describe.each([
  ['Visual', TipTapEditor],
  ['Markdown', MarkdownEditor]
] as const)('timestamp pills in the %s editor', (_, Editor) => {
  it('shows a timestamp token as a pill and keeps the token in the text', async () => {
    const { api, container } = await renderEditor(Editor);
    api.focus('end');
    api.insertText(`Call ${token} later`);
    api.focus('start');

    await vi.waitFor(() => expect(timestampPill(container)).not.toBeNull());
    expect(timestampPill(container)!.querySelector('time')?.getAttribute('datetime')).toBe(isoTime);
    // innerText skips the source text that the Visual editor hides with CSS.
    expect(container.innerText).not.toContain(token);
    expect(api.getText()).toBe(`Call ${token} later`);
  });

  it('deletes the whole token with Backspace', async () => {
    const { api, container } = await renderEditor(Editor);
    api.focus('end');
    api.insertText(`Call ${token}`);
    api.focus('end');
    await vi.waitFor(() => expect(timestampPill(container)).not.toBeNull());

    await userEvent.keyboard('{Backspace}');

    expect(api.getText()).toBe('Call ');
    expect(timestampPill(container)).toBeNull();
  });

  it('reveals the token source on click', async () => {
    const { api, container } = await renderEditor(Editor);
    api.focus('end');
    api.insertText(`Call ${token} later`);
    api.focus('end');
    await vi.waitFor(() => expect(timestampPill(container)).not.toBeNull());

    timestampPill(container)!.click();

    await vi.waitFor(() => expect(timestampPill(container)).toBeNull());
    expect(container.textContent).toContain(token);
  });

  // Message rendering does not render timestamps in code or quotes either.
  it.each([
    `Use \`${token}\` for times`,
    `> Quoted ${token}`,
    '```\n' + token + '\n```',
    `[${token}](https://example.test)`
  ])('keeps the token as source in %s', async (source) => {
    const { api, container } = await renderEditor(Editor);
    api.setContent(source);

    await vi.waitFor(() => expect(container.textContent).toContain(token));
    expect(timestampPill(container)).toBeNull();
  });

  it('jumps over the pill with the arrow keys', async () => {
    const { api, container } = await renderEditor(Editor);
    api.focus('end');
    api.insertText(`${token} later`);
    api.focus('start');
    await vi.waitFor(() => expect(timestampPill(container)).not.toBeNull());

    await userEvent.keyboard('{ArrowRight}!');
    expect(api.getText()).toBe(`${token}! later`);
    await userEvent.keyboard('{Backspace}{ArrowLeft}Call ');
    expect(api.getText()).toBe(`Call ${token} later`);
    expect(timestampPill(container)).not.toBeNull();
  });

  const mac = navigator.platform.startsWith('Mac');
  const wordKey = mac ? 'Alt' : 'Control';
  const line = `Call ${token} later`;
  // The other line ends below the pill, so vertical moves cross its hidden source.
  const other = 'A second line';
  it.each([
    ['word left', `{${wordKey}>}{ArrowLeft}{ArrowLeft}{/${wordKey}}`, line, 'end'],
    ['word right', `{${wordKey}>}{ArrowRight}{ArrowRight}{/${wordKey}}`, line, 'start'],
    ['Home', mac ? '{Meta>}{ArrowLeft}{/Meta}' : '{Home}', line, 'end'],
    ['End', mac ? '{Meta>}{ArrowRight}{/Meta}' : '{End}', line, 'start'],
    ['Up', '{ArrowUp}', `${line}\n\n${other}`, 'end'],
    ['Down', `${'{ArrowRight}'.repeat(other.length)}{ArrowDown}`, `${other}\n\n${line}`, 'start']
  ] as const)('never stops the caret inside the pill on %s', async (_, keys, source, position) => {
    const { api, container } = await renderEditor(Editor);
    api.setContent(source);
    api.focus(position);
    await vi.waitFor(() => expect(timestampPill(container)).not.toBeNull());
    const before = api.getText();

    await userEvent.keyboard(keys);
    expect(timestampPill(container)).not.toBeNull();
    await userEvent.keyboard('X');
    expect(api.getText()).toContain(token);
    expect(api.getText().replace('X', '')).toBe(before);
  });
});

it('moves a browser caret out of the hidden pill source in the Visual editor', async () => {
  const { api, container } = await renderEditor(TipTapEditor);
  api.setContent(`Call ${token} later`);
  api.focus('end');
  await vi.waitFor(() => expect(timestampPill(container)).not.toBeNull());

  // A browser could place the caret in the hidden source; the editor must not reveal it.
  const source = container.querySelector('.composer-pill-source')!.firstChild!;
  window.getSelection()!.collapse(source, 3);
  await vi.waitFor(() => expect(timestampPill(container)).not.toBeNull());
  await userEvent.keyboard('X');

  expect(api.getText()).toContain(token);
  expect(timestampPill(container)).not.toBeNull();
});
