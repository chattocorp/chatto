import { describe, expect, it } from 'vitest';
import { createComposerExtensions } from './extensions';
import { MarkdownManager } from '@tiptap/markdown';
import { getSchema } from '@tiptap/core';
import { EditorState } from '@tiptap/pm/state';
import { getSerializedMarkdown, parseMarkdownForEditor } from './markdown';

function roundTrip(source: string) {
  const extensions = createComposerExtensions('');
  const manager = new MarkdownManager({ extensions });
  const json = parseMarkdownForEditor(source, (text) => manager.parse(text));
  const schema = getSchema(extensions);
  const state = EditorState.create({ schema, doc: schema.nodeFromJSON(json) });
  return getSerializedMarkdown({ state, getMarkdown: () => manager.serialize(json) });
}

describe('createComposerExtensions', () => {
  it.each([
    '+',
    '+ item',
    '> + quoted',
    '- + nested',
    '+ **bold**',
    '[x](https://a.com "t\n+ b")',
    '```diff\n+ b\n```',
    '```svg rendered\n<svg xmlns="http://www.w3.org/2000/svg"/>\n```',
    '```mermaid\nflowchart LR\nA[One] --> B[Two]\n```',
    '```mermaid rendered\nflowchart LR\nA --> B\n```',
    '```ansi rendered\nART\n```'
  ])('preserves Markdown through the visual editor (%#)', (source) => {
    expect(roundTrip(source)).toBe(source);
  });

  it.each([
    '- a\n\n    + b',
    '1. a\n\n    + b',
    '[^1]\n\n[^1]: d\n\n    + b',
    'press ` now\n\n+ b\n\nthen ` again',
    '`a\n+ b`'
  ])('keeps literal plus signs across block boundaries (%#)', (source) => {
    expect(roundTrip(source)).toContain('+ b');
  });

  it('keeps plus signs in the language label of a nested fence', () => {
    expect(roundTrip('- ```diff + x\n  y\n  ```')).toContain('```diff + x');
  });

  it('builds the complete composer extension set with the active placeholder', () => {
    const extensions = createComposerExtensions('Write a message');

    expect(extensions.map(({ name }) => name)).toEqual([
      'starterKit',
      'bulletList',
      'bold',
      'underline',
      'link',
      'markdown',
      'unsupportedLinkProtocol',
      'footnoteReference',
      'footnoteDefinition',
      'codeBlock',
      'selectedTextInlineCodeShortcut',
      'markdownLinkInputRule',
      'markdownAutolinkInputRule',
      'normalizeMarkdownAutolinks',
      'completedMarkdownCodeFence',
      'markdownListMarkerAfterHardBreak',
      'trailingParagraphAfterCodeBlock',
      'clearMarksOnEmptyDocument',
      'placeholder'
    ]);
    expect(extensions.at(-1)?.options.placeholder).toBe('Write a message');
  });

  it('creates isolated extension instances for every editor', () => {
    const first = createComposerExtensions('First');
    const second = createComposerExtensions('Second');

    expect(first).toHaveLength(second.length);
    first.forEach((extension, index) => {
      expect(extension).not.toBe(second[index]);
    });
  });
});
