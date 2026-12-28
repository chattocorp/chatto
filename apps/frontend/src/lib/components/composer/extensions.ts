import { opensCompactFence, closesCompactFence } from '$lib/compactFence';
import {
  hasAutoLinkPrefix,
  hasAllowedLinkProtocol,
  isAllowedMarkdownLink
} from '$lib/markdownLinks';
import {
  Extension,
  InputRule,
  markInputRule,
  markPasteRule,
  mergeAttributes,
  type MarkdownParseHelpers,
  type MarkdownRendererHelpers,
  type MarkdownToken
} from '@tiptap/core';
import type { Node as ProseMirrorNode, Schema } from '@tiptap/pm/model';
import { Plugin, PluginKey, TextSelection } from '@tiptap/pm/state';
import StarterKit from '@tiptap/starter-kit';
import Bold, {
  starInputRegex,
  starPasteRegex,
  underscoreInputRegex,
  underscorePasteRegex
} from '@tiptap/extension-bold';
import Underline from '@tiptap/extension-underline';
import Link from '@tiptap/extension-link';
import { inlinePills } from './inlinePills';
import CodeBlockLowlight from '@tiptap/extension-code-block-lowlight';
import { Markdown } from '@tiptap/markdown';
import Placeholder from '@tiptap/extension-placeholder';
import { lowlight, normalizeCodeLanguage, resolveCodeLanguage } from '$lib/codeHighlighting';
import { createCodeLanguageDetectionPlugin } from './codeLanguageDetection';
import { isDefaultEmptyDocument, isHttpMarkdownAutolink } from './markdown';
import { FootnoteDefinition, FootnoteReference } from './footnotes';

const markdownLinkInputRegex = /(^|\s)\[([^\]\n]+)\]\((https?:\/\/[^\s)]+)\)$/;
const markdownAutolinkInputRegex = /(^|\s)<(https?:\/\/[^\s<>]+)>$/i;
const codeFenceLineRegex = /^```([\w-]+)?$/;
const markdownBulletListLineRegex = /^[ \t]{0,3}[-+*]\s(.*)$/;
const markdownOrderedListLineRegex = /^[ \t]{0,3}(\d{1,9})[.)]\s(.*)$/;

/** Use the Markdown parser's emphasis boundaries, including its code exclusions. */
const ComposerBold = Bold.extend({
  parseMarkdown(token, helpers) {
    const content = helpers.parseInline(token.tokens ?? []);
    if (!token.raw?.startsWith('__')) return helpers.applyMark('bold', content);
    // Inline code excludes other marks in the editor schema. Keep its text
    // literal even when a surrounding underline span contains it.
    return content.map((node) =>
      node.type === 'text' && !node.marks?.some((mark) => mark.type === 'code')
        ? { ...node, marks: [...(node.marks ?? []), { type: 'underline' }] }
        : node
    );
  },
  addInputRules() {
    return [markInputRule({ find: starInputRegex, type: this.type })];
  },
  addPasteRules() {
    return [markPasteRule({ find: starPasteRegex, type: this.type })];
  }
});

/** Underline uses double underscores; strong tokens are parsed by ComposerBold. */
const ComposerUnderline = Underline.extend({
  // An undefined field inherits Tiptap's ++ tokenizer. Override it explicitly;
  // ComposerBold handles the standard parser's double-underscore tokens.
  markdownTokenizer: {
    name: 'underline',
    level: 'inline',
    tokenize: () => undefined
  },
  renderMarkdown: (node, helpers) => `__${helpers.renderChildren(node)}__`,
  addInputRules() {
    return [markInputRule({ find: underscoreInputRegex, type: this.type })];
  },
  addPasteRules() {
    return [markPasteRule({ find: underscorePasteRegex, type: this.type })];
  }
});

/** Tiptap must only decorate saved languages, never guess during rendering. */
const editorCodeHighlighting = {
  ...lowlight,
  registered: (language: string) => lowlight.registered(resolveCodeLanguage(language) ?? language),
  highlight: (language: string, value: string) =>
    lowlight.highlight(resolveCodeLanguage(language) ?? language, value),
  highlightAuto: () => ({ type: 'root' as const, children: [] })
};

export const ComposerCodeBlockLowlight = CodeBlockLowlight.extend({
  addProseMirrorPlugins() {
    return [...(this.parent?.() ?? []), createCodeLanguageDetectionPlugin()];
  },
  renderHTML({ node, HTMLAttributes }) {
    const language = normalizeCodeLanguage(node.attrs.language);

    return [
      'pre',
      mergeAttributes(this.options.HTMLAttributes, HTMLAttributes, {
        'data-language': language
      }),
      [
        'code',
        {
          class: language ? this.options.languageClassPrefix + language : null
        },
        0
      ]
    ];
  }
});

const markdownAutolinkAttribute = 'markdownAutolink';
const closedMarkdownAutolink = 'closed';
const unclosedMarkdownAutolink = 'unclosed';
const bareMarkdownAutolink = 'bare';

function isMarkdownAutolinkToken(token: MarkdownToken): boolean {
  const raw = token.raw ?? '';
  return isHttpMarkdownAutolink(raw) && raw.slice(1, -1) === (token.href ?? '');
}

/** Consume unsupported URIs as text before Marked can link a nested web URL. */
const UnsupportedLinkProtocol = Extension.create({
  name: 'unsupportedLinkProtocol',
  markdownTokenizer: {
    name: 'unsupportedLinkProtocol',
    level: 'inline',
    start: (source) => source.search(/[a-z][a-z0-9+.-]*:/i),
    tokenize(source) {
      const raw = source.match(/^[a-z][a-z0-9+.-]*:(?:https?:\/\/|www\.)[^\s<>]*/i)?.[0];
      if (raw && !hasAllowedLinkProtocol(raw)) {
        return { type: 'unsupportedLinkProtocol', raw };
      }
    }
  },
  parseMarkdown: (token) => ({ type: 'text', text: token.raw ?? '' })
});

export const ComposerLink = Link.extend({
  inclusive: false,

  addAttributes() {
    return {
      ...this.parent?.(),
      // Preserve author intent even when an explicit label is the URL itself.
      explicitLabel: { default: false, rendered: false },
      [markdownAutolinkAttribute]: {
        default: false,
        rendered: false
      }
    };
  },

  parseMarkdown(token: MarkdownToken, helpers: MarkdownParseHelpers) {
    // Marked also detects bare domains and email addresses when restoring Markdown.
    const raw = token.raw ?? '';
    if (
      !isAllowedMarkdownLink(token.href ?? '') ||
      (!raw.startsWith('[') && !raw.startsWith('<') && !hasAutoLinkPrefix(raw))
    ) {
      return helpers.parseInline(token.tokens ?? []);
    }
    return helpers.applyMark('link', helpers.parseInline(token.tokens ?? []), {
      href: token.href,
      title: token.title || null,
      explicitLabel: raw.startsWith('['),
      [markdownAutolinkAttribute]: isMarkdownAutolinkToken(token)
        ? closedMarkdownAutolink
        : raw.startsWith('[')
          ? false
          : bareMarkdownAutolink
    });
  },

  renderMarkdown(node, helpers: MarkdownRendererHelpers) {
    const href = node.attrs?.href ?? '';
    const title = node.attrs?.title ?? '';
    const text = helpers.renderChildren(node);

    if (node.attrs?.[markdownAutolinkAttribute] === closedMarkdownAutolink && !title) {
      return `<${text}>`;
    }

    if (node.attrs?.[markdownAutolinkAttribute] === unclosedMarkdownAutolink && !title) return text;

    // Automatic URLs must stay automatic when sent or switched to source mode.
    if (node.attrs?.[markdownAutolinkAttribute] === bareMarkdownAutolink && !title) return text;

    return title ? `[${text}](${href} "${title}")` : `[${text}](${href})`;
  }
});

const SelectedTextInlineCodeShortcut = Extension.create({
  name: 'selectedTextInlineCodeShortcut',

  addKeyboardShortcuts() {
    return {
      '`': () => (this.editor.state.selection.empty ? false : this.editor.commands.toggleCode())
    };
  }
});

function paragraphTextWithLineBreaks(node: ProseMirrorNode) {
  return node.textBetween(0, node.content.size, '\n', '\n');
}

function createParagraphFromText(schema: Schema, text: string) {
  const paragraph = schema.nodes.paragraph;
  const hardBreak = schema.nodes.hardBreak;
  if (!text) return paragraph.create();

  const content = text.split('\n').flatMap((line, index, lines) => {
    const nodes = [];
    if (line) nodes.push(schema.text(line));
    if (index < lines.length - 1 && hardBreak) nodes.push(hardBreak.create());
    return nodes;
  });

  return paragraph.create(null, content);
}

function buildCodeFenceReplacement({
  schema,
  paragraph,
  openLineIndex,
  closeLineIndex,
  appendTrailingParagraph
}: {
  schema: Schema;
  paragraph: Parameters<typeof paragraphTextWithLineBreaks>[0];
  openLineIndex: number;
  closeLineIndex: number;
  appendTrailingParagraph: boolean;
}) {
  const text = paragraphTextWithLineBreaks(paragraph);
  const lines = text.split('\n');
  const opening = lines[openLineIndex];
  const codeBlock = schema.nodes.codeBlock;
  if (!codeBlock) return null;
  const beforeText = lines.slice(0, openLineIndex).join('\n');
  const afterText = lines.slice(closeLineIndex + 1).join('\n');
  const compact = opensCompactFence(opening);
  const codeText = compact
    ? lines
        .slice(openLineIndex, closeLineIndex + 1)
        .join('\n')
        .slice(3)
        .replace(/\n?```[ \t]*$/, '')
    : lines.slice(openLineIndex + 1, closeLineIndex).join('\n');
  const language = opening.match(codeFenceLineRegex)?.[1] || null;

  const nodes = [];
  const beforeNode = beforeText ? createParagraphFromText(schema, beforeText) : null;
  if (beforeNode) nodes.push(beforeNode);
  const codeNode = codeBlock.create(
    language ? { language } : undefined,
    codeText ? schema.text(codeText) : null
  );
  nodes.push(codeNode);
  if (afterText) {
    nodes.push(createParagraphFromText(schema, afterText));
  } else if (appendTrailingParagraph) {
    nodes.push(schema.nodes.paragraph.create());
  }

  return { nodes, codeNode, beforeNodeSize: beforeNode?.nodeSize ?? 0 };
}

function buildListMarkerReplacement({
  schema,
  paragraph,
  markerLineIndex
}: {
  schema: Schema;
  paragraph: Parameters<typeof paragraphTextWithLineBreaks>[0];
  markerLineIndex: number;
}) {
  const text = paragraphTextWithLineBreaks(paragraph);
  const lines = text.split('\n');
  const markerLine = lines[markerLineIndex] ?? '';
  const bulletMatch = markerLine.match(markdownBulletListLineRegex);
  const orderedMatch = markerLine.match(markdownOrderedListLineRegex);
  if (!bulletMatch && !orderedMatch) return null;

  const listNodeType = bulletMatch ? schema.nodes.bulletList : schema.nodes.orderedList;
  const listItem = schema.nodes.listItem;
  const paragraphNode = schema.nodes.paragraph;
  if (!listNodeType || !listItem || !paragraphNode) return null;

  const itemText = bulletMatch ? (bulletMatch[1] ?? '') : (orderedMatch?.[2] ?? '');
  const beforeText = lines.slice(0, markerLineIndex).join('\n');
  const afterText = lines.slice(markerLineIndex + 1).join('\n');
  const beforeNode = beforeText ? createParagraphFromText(schema, beforeText) : null;
  const itemParagraph = itemText
    ? paragraphNode.create(null, schema.text(itemText))
    : paragraphNode.create();
  const listAttrs = orderedMatch ? { start: Number.parseInt(orderedMatch[1], 10) } : undefined;
  const listNode = listNodeType.create(listAttrs, listItem.create(null, itemParagraph));
  const nodes = [];

  if (beforeNode) nodes.push(beforeNode);
  nodes.push(listNode);
  if (afterText) nodes.push(createParagraphFromText(schema, afterText));

  return {
    nodes,
    itemText,
    listNode,
    beforeNodeSize: beforeNode?.nodeSize ?? 0
  };
}

export const MarkdownLinkInputRule = Extension.create({
  name: 'markdownLinkInputRule',

  addInputRules() {
    return [
      new InputRule({
        find: markdownLinkInputRegex,
        handler: ({ state, range, match }) => {
          const prefix = match[1] ?? '';
          const label = match[2];
          const href = match[3];
          const linkType = state.schema.marks.link;
          if (!label || !href || !linkType) return null;

          const from = range.from + prefix.length;
          const to = range.to;
          const tr = state.tr;

          tr.delete(from, to);
          tr.insertText(label, from);
          tr.addMark(from, from + label.length, linkType.create({ href, explicitLabel: true }));
          tr.removeStoredMark(linkType);
        }
      })
    ];
  }
});

export const MarkdownAutolinkInputRule = Extension.create({
  name: 'markdownAutolinkInputRule',

  addInputRules() {
    return [
      new InputRule({
        find: markdownAutolinkInputRegex,
        handler: ({ state, range, match }) => {
          const prefix = match[1] ?? '';
          const href = match[2];
          const linkType = state.schema.marks.link;
          if (!href || !linkType) return null;

          const from = range.from + prefix.length;
          const tr = state.tr;

          tr.delete(from, range.to);
          tr.insertText(href, from);
          tr.addMark(
            from,
            from + href.length,
            linkType.create({ href, [markdownAutolinkAttribute]: closedMarkdownAutolink })
          );
          tr.removeStoredMark(linkType);
        }
      })
    ];
  }
});

export const NormalizeMarkdownAutolinks = Extension.create({
  name: 'normalizeMarkdownAutolinks',

  addProseMirrorPlugins() {
    return [
      new Plugin({
        key: new PluginKey('normalizeMarkdownAutolinks'),
        appendTransaction: (transactions, _oldState, newState) => {
          if (!transactions.some((transaction) => transaction.docChanged)) return null;

          const linkType = newState.schema.marks.link;
          if (!linkType) return null;

          const tr = newState.tr;
          let changed = false;

          const hasUnescapedOpeningAngleBefore = (position: number) => {
            const textBefore = newState.doc.textBetween(Math.max(0, position - 64), position);
            if (!textBefore.endsWith('<')) return false;

            let precedingBackslashes = 0;
            for (
              let index = textBefore.length - 2;
              index >= 0 && textBefore[index] === '\\';
              index -= 1
            ) {
              precedingBackslashes += 1;
            }
            return precedingBackslashes % 2 === 0;
          };

          newState.doc.descendants((node, position) => {
            if (!node.isText) return;

            const link = node.marks.find((mark) => mark.type === linkType);
            if (!link) return;

            const currentAutolink = link.attrs[markdownAutolinkAttribute];
            const hasURLText =
              (node.text === link.attrs.href || `http://${node.text}` === link.attrs.href) &&
              !link.attrs.title;
            const isPlainURLLink = hasURLText && node.marks.length === 1;
            let nextAutolink:
              | false
              | typeof closedMarkdownAutolink
              | typeof unclosedMarkdownAutolink
              | typeof bareMarkdownAutolink = false;

            if (currentAutolink === closedMarkdownAutolink && isPlainURLLink) {
              nextAutolink = closedMarkdownAutolink;
            } else if (
              isPlainURLLink &&
              !link.attrs.explicitLabel &&
              hasUnescapedOpeningAngleBefore(position)
            ) {
              nextAutolink = unclosedMarkdownAutolink;
            } else if (hasURLText && !link.attrs.explicitLabel) {
              nextAutolink = bareMarkdownAutolink;
            }

            if (currentAutolink === nextAutolink) return;

            tr.removeMark(position, position + node.nodeSize, link);
            tr.addMark(
              position,
              position + node.nodeSize,
              linkType.create({
                ...link.attrs,
                [markdownAutolinkAttribute]: nextAutolink
              })
            );
            changed = true;
          });

          return changed ? tr : null;
        }
      })
    ];
  }
});

export const CompletedMarkdownCodeFence = Extension.create({
  name: 'completedMarkdownCodeFence',

  addProseMirrorPlugins() {
    return [
      new Plugin({
        key: new PluginKey('completedMarkdownCodeFence'),
        appendTransaction: (transactions, _oldState, newState) => {
          if (!transactions.some((transaction) => transaction.docChanged)) return null;

          let paragraphPos = 0;
          for (let index = 0; index < newState.doc.childCount; index += 1) {
            const paragraph = newState.doc.child(index);
            const currentParagraphPos = paragraphPos;
            paragraphPos += paragraph.nodeSize;
            if (paragraph.type.name !== 'paragraph') continue;

            const lines = paragraphTextWithLineBreaks(paragraph).split('\n');
            for (let openLineIndex = 0; openLineIndex < lines.length; openLineIndex += 1) {
              const compact = opensCompactFence(lines[openLineIndex]);
              if (!compact && !codeFenceLineRegex.test(lines[openLineIndex])) continue;

              for (
                let closeLineIndex = compact ? openLineIndex : openLineIndex + 1;
                closeLineIndex < lines.length;
                closeLineIndex += 1
              ) {
                if (
                  compact
                    ? !closesCompactFence(lines[closeLineIndex])
                    : lines[closeLineIndex] !== '```'
                )
                  continue;

                const appendTrailingParagraph =
                  currentParagraphPos + paragraph.nodeSize === newState.doc.content.size &&
                  closeLineIndex === lines.length - 1;
                const replacement = buildCodeFenceReplacement({
                  schema: newState.schema,
                  paragraph,
                  openLineIndex,
                  closeLineIndex,
                  appendTrailingParagraph
                });
                if (!replacement) return null;

                const tr = newState.tr.replaceWith(
                  currentParagraphPos,
                  currentParagraphPos + paragraph.nodeSize,
                  replacement.nodes
                );
                const codeEnd =
                  currentParagraphPos + replacement.beforeNodeSize + replacement.codeNode.nodeSize;
                tr.setSelection(TextSelection.near(tr.doc.resolve(codeEnd + 1), 1));
                return tr;
              }
            }
          }

          return null;
        }
      })
    ];
  }
});

export const MarkdownListMarkerAfterHardBreak = Extension.create({
  name: 'markdownListMarkerAfterHardBreak',

  addProseMirrorPlugins() {
    return [
      new Plugin({
        key: new PluginKey('markdownListMarkerAfterHardBreak'),
        appendTransaction: (transactions, _oldState, newState) => {
          if (!transactions.some((transaction) => transaction.docChanged)) return null;

          const selectionFrom = newState.selection.$from;
          if (selectionFrom.depth !== 1 || selectionFrom.parent.type.name !== 'paragraph') {
            return null;
          }

          const paragraph = selectionFrom.parent;
          const paragraphPos = selectionFrom.before(1);
          const textBeforeCursor = paragraph.textBetween(0, selectionFrom.parentOffset, '\n', '\n');
          const currentLineIndex = textBeforeCursor.split('\n').length - 1;
          const currentLine = textBeforeCursor.split('\n').at(-1) ?? '';

          if (
            !markdownBulletListLineRegex.test(currentLine) &&
            !markdownOrderedListLineRegex.test(currentLine)
          ) {
            return null;
          }

          const replacement = buildListMarkerReplacement({
            schema: newState.schema,
            paragraph,
            markerLineIndex: currentLineIndex
          });
          if (!replacement) return null;

          const listPosition = paragraphPos + replacement.beforeNodeSize;
          const selectionPosition = listPosition + 3 + replacement.itemText.length;
          const tr = newState.tr.replaceWith(
            paragraphPos,
            paragraphPos + paragraph.nodeSize,
            replacement.nodes
          );
          tr.setSelection(TextSelection.create(tr.doc, selectionPosition));
          return tr;
        }
      })
    ];
  }
});

export const TrailingParagraphAfterCodeBlock = Extension.create({
  name: 'trailingParagraphAfterCodeBlock',

  addProseMirrorPlugins() {
    return [
      new Plugin({
        key: new PluginKey('trailingParagraphAfterCodeBlock'),
        appendTransaction: (_transactions, _oldState, newState) => {
          const paragraph = newState.schema.nodes.paragraph;
          const lastChild = newState.doc.lastChild;
          if (!paragraph || !lastChild || lastChild.type.name !== 'codeBlock') return null;

          return newState.tr.insert(newState.doc.content.size, paragraph.create());
        }
      })
    ];
  }
});

export const ClearMarksOnEmptyDocument = Extension.create({
  name: 'clearMarksOnEmptyDocument',

  addProseMirrorPlugins() {
    return [
      new Plugin({
        key: new PluginKey('clearMarksOnEmptyDocument'),
        appendTransaction: (transactions, _oldState, newState) => {
          if (!transactions.some((transaction) => transaction.docChanged)) return null;
          if (!isDefaultEmptyDocument(newState.doc)) return null;
          if ((newState.storedMarks?.length ?? 0) === 0) return null;

          return newState.tr.setStoredMarks([]);
        }
      })
    ];
  }
});

/** Build the complete, deliberately constrained extension set for the composer. */
export function createComposerExtensions(placeholder: string, context?: Map<unknown, unknown>) {
  const link = context
    ? ComposerLink.extend({
        addProseMirrorPlugins() {
          return [...(this.parent?.() ?? []), inlinePills(context)];
        }
      })
    : ComposerLink;
  return [
    StarterKit.configure({
      // Keep the composer subset aligned with the rendered message markdown.
      codeBlock: false,
      bold: false,
      underline: false,
      horizontalRule: false,
      trailingNode: false,
      link: false
    }),
    ComposerBold.configure(),
    ComposerUnderline.configure(),
    link.configure({
      autolink: true,
      shouldAutoLink: hasAutoLinkPrefix,
      isAllowedUri: (url, { defaultValidate }) =>
        (hasAutoLinkPrefix(url) || isAllowedMarkdownLink(url)) && defaultValidate(url),
      linkOnPaste: true,
      openOnClick: false,
      enableClickSelection: true
    }),
    Markdown.configure({
      markedOptions: {
        breaks: true
      }
    }),
    UnsupportedLinkProtocol.configure(),
    FootnoteReference.configure(),
    FootnoteDefinition.configure(),
    ComposerCodeBlockLowlight.configure({ lowlight: editorCodeHighlighting }),
    SelectedTextInlineCodeShortcut.configure(),
    MarkdownLinkInputRule.configure(),
    MarkdownAutolinkInputRule.configure(),
    NormalizeMarkdownAutolinks.configure(),
    CompletedMarkdownCodeFence.configure(),
    MarkdownListMarkerAfterHardBreak.configure(),
    TrailingParagraphAfterCodeBlock.configure(),
    ClearMarksOnEmptyDocument.configure(),
    Placeholder.configure({ placeholder })
  ];
}
