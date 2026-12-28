import { opensCompactFence, closesCompactFence } from './compactFence';
import MarkdownIt from 'markdown-it';
import { parseArtifactFence, type ArtifactFence } from './artifactFence';
import { MAX_SVG_SOURCE_LENGTH } from './svgPolicy';
import { isMermaidSourceAllowed, MAX_MERMAID_PREVIEWS } from './mermaid/policy';
import footnotePlugin from 'markdown-it-footnote';
import type StateInline from 'markdown-it/lib/rules_inline/state_inline.mjs';
import type StateCore from 'markdown-it/lib/rules_core/state_core.mjs';
import type StateBlock from 'markdown-it/lib/rules_block/state_block.mjs';
import type Token from 'markdown-it/lib/token.mjs';
import { configureMarkdownLinks } from './markdownLinks';
import { renderedLinkTarget } from '$lib/navigation/renderedLink';
import { collectMentionHandles, MENTIONS_ENV_KEY, mentionPlugin } from '$lib/markdownMentions';
import { m } from '$lib/i18n/messages';
import { emojiPlugin } from './markdownEmoji';

type CodeHighlightingModule = typeof import('$lib/codeHighlighting');

/**
 * Disabled markdown-it rules - we only allow a subset of markdown syntax.
 */
const DISABLED_RULES = [
  // Block-level
  'lheading',
  'hr',
  'reference',
  // Inline
  'image',
  'html_inline',
  // Backslash escapes turn `\_` into a literal `_`, which eats the arms of
  // common kaomoji like ¯\_(ツ)_/¯. Chat users type literal backslashes far
  // more often than they need CommonMark escapes; code spans still work for
  // escaping markdown chars when needed.
  'escape'
] as const;

// Combining marks belong to their word even when text is not NFC-normalized.
const WORD_START = /^(?:\p{L}|\p{N}|\p{M})/u;
const WORD_END = /(?:\p{L}|\p{N}|\p{M})$/u;
const PARENTHESIZED_GLYPH = /^\([\p{L}\p{N}\p{S}]\p{M}*\)/u;
const MAX_TABLE_COLUMNS = 64;
const MAX_TABLE_ROWS = 256;
const MAX_TABLE_CELLS = 4_096;
const MAX_TABLE_CELLS_PER_MESSAGE = 8_192;
const tableCellCountKey = Symbol('tableCellCount');
const ansiArtKey = Symbol('ansiArt');
const MAX_ANSI_BLOCKS = 4;
const svgPreviewCountKey = Symbol('svgPreviewCount');
const MAX_SVG_PREVIEWS = 4;
const mermaidPreviewCountKey = Symbol('mermaidPreviewCount');

type MarkdownBlockRule = (
  state: StateBlock,
  startLine: number,
  endLine: number,
  silent: boolean
) => boolean;

function getBlockLine(state: StateBlock, line: number): string {
  const start = state.bMarks[line] + state.tShift[line];
  return state.src.slice(start, state.eMarks[line]);
}

function splitEscapedTableRow(row: string): string[] {
  const cells: string[] = [];
  let lastPosition = 0;
  let current = '';
  let escaped = false;

  for (let position = 0; position < row.length; position++) {
    const char = row[position];
    if (char === '|' && !escaped) {
      cells.push(current + row.slice(lastPosition, position));
      current = '';
      lastPosition = position + 1;
    } else if (char === '|' && escaped) {
      current += row.slice(lastPosition, position - 1);
      lastPosition = position;
    }

    escaped = char === '\\';
  }
  cells.push(current + row.slice(lastPosition));

  return cells;
}

function tableColumnCount(state: StateBlock, startLine: number, endLine: number): number | null {
  if (startLine + 2 > endLine) return null;

  const delimiterLine = getBlockLine(state, startLine + 1);
  if (!/^[|:\-\t ]+$/.test(delimiterLine)) return null;

  const delimiters = delimiterLine.split('|');
  if (delimiters[0]?.trim() === '') delimiters.shift();
  if (delimiters.at(-1)?.trim() === '') delimiters.pop();
  if (delimiters.length === 0 || delimiters.some((cell) => !/^:?-+:?$/.test(cell.trim()))) {
    return null;
  }

  const headerLine = getBlockLine(state, startLine).trim();
  if (!headerLine.includes('|')) return null;

  const headers = splitEscapedTableRow(headerLine);
  if (headers[0] === '') headers.shift();
  if (headers.at(-1) === '') headers.pop();

  return headers.length === delimiters.length ? headers.length : null;
}

function countTableCells(
  state: StateBlock,
  startLine: number,
  endLine: number,
  columnCount: number
): number {
  let rowCount = 1;
  const terminatorRules = state.md.block.ruler.getRules('blockquote');

  for (let line = startLine + 2; line < endLine; line++) {
    if (state.sCount[line] < state.blkIndent) break;
    if (state.sCount[line] - state.blkIndent >= 4) break;
    if (terminatorRules.some((rule) => rule(state, line, endLine, true))) break;
    if (!getBlockLine(state, line).trim()) break;

    rowCount++;
    if (rowCount > MAX_TABLE_ROWS || rowCount * columnCount > MAX_TABLE_CELLS) {
      return MAX_TABLE_CELLS + 1;
    }
  }

  return rowCount * columnCount;
}

function boundedTableRule(tableRule: MarkdownBlockRule): MarkdownBlockRule {
  return (state, startLine, endLine, silent) => {
    const columnCount = tableColumnCount(state, startLine, endLine);
    if (columnCount === null) return false;
    if (columnCount > MAX_TABLE_COLUMNS) return false;

    const cellCount = countTableCells(state, startLine, endLine, columnCount);
    const renderedCellCount = (state.env[tableCellCountKey] as number | undefined) ?? 0;
    if (
      cellCount > MAX_TABLE_CELLS ||
      renderedCellCount + cellCount > MAX_TABLE_CELLS_PER_MESSAGE
    ) {
      return false;
    }

    const parsed = tableRule(state, startLine, endLine, silent);
    if (parsed && !silent) state.env[tableCellCountKey] = renderedCellCount + cellCount;
    return parsed;
  };
}

/**
 * Inline rule that consumes `*` or `_` marker runs as literal text when they
 * occur inside words or surround only punctuation. Unicode letters, numbers,
 * and combining marks are word characters. Single-marker, parenthesized
 * one-glyph faces stay literal by shape, not by the glyph's writing system.
 */
function wordBoundaryEmphasis(state: StateInline, silent: boolean): boolean {
  const start = state.pos;
  const marker = state.src.charCodeAt(start);
  if (marker !== 0x2a /* * */ && marker !== 0x5f /* _ */) return false;

  let runEnd = start + 1;
  while (runEnd < state.posMax && state.src.charCodeAt(runEnd) === marker) {
    runEnd++;
  }
  const runLength = runEnd - start;

  // Preserve faces such as _(ツ)_ and *(x)* without classifying their letters
  // as punctuation. Longer parenthesized words remain eligible for emphasis.
  if (runLength === 1 && state.src[runEnd] === '(') {
    const face = PARENTHESIZED_GLYPH.exec(state.src.slice(runEnd, state.posMax));
    const close = runEnd + (face?.[0].length ?? 0);
    if (
      face &&
      close < state.posMax &&
      state.src.charCodeAt(close) === marker &&
      state.src.charCodeAt(close + 1) !== marker
    ) {
      if (!silent) state.pending += state.src.slice(start, close + 1);
      state.pos = close + 1;
      return true;
    }
  }

  // Two UTF-16 code units include a complete adjacent supplementary character.
  const beforeWord = WORD_END.test(state.src.slice(Math.max(0, start - 2), start));
  const afterWord = WORD_START.test(state.src.slice(runEnd, runEnd + 2));

  // Single-marker intraword runs are definitely literal (`snake_case`,
  // `foo*bar*baz`). Double-marker runs are still allowed so bold can end next
  // to a following word (`**bold**text`).
  const intraword = runLength === 1 && beforeWord && afterWord;
  // Punctuation-only runs stay literal. Search both directions so a closing
  // marker after punctuation in real text still works, as in **word:** **next**.
  let punctuationOnly = false;
  if (!beforeWord && !afterWord) {
    let forwardOK = true;
    for (let i = runEnd; i < state.posMax; i++) {
      if (state.src.charCodeAt(i) === marker) break;
      if (WORD_START.test(state.src.slice(i, i + 2))) {
        forwardOK = false;
        break;
      }
    }
    if (forwardOK) {
      punctuationOnly = true;
      for (let i = start - 1; i >= 0; i--) {
        if (state.src.charCodeAt(i) === marker) break;
        if (WORD_START.test(state.src.slice(i, i + 2))) {
          punctuationOnly = false;
          break;
        }
      }
    }
  }
  if (intraword || punctuationOnly) {
    if (!silent) state.pending += state.src.slice(start, runEnd);
    state.pos = runEnd;
    return true;
  }

  return false;
}

let md: MarkdownIt | null = null;
let codeHighlighting: CodeHighlightingModule | null = null;

type LowlightText = {
  type: 'text';
  value: string;
};

type LowlightElement = {
  type: 'element';
  tagName: string;
  properties?: Record<string, unknown>;
  children?: LowlightNode[];
};

type LowlightNode =
  | LowlightText
  | LowlightElement
  | {
      type: string;
      children?: LowlightNode[];
    };

function escapeHtml(value: string): string {
  return value
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;');
}

function escapeAttribute(value: string): string {
  // HTML normalizes literal CR/CRLF before parsing attributes. An entity keeps
  // carriage-return commands intact when code is copied from data-copy-source.
  return escapeHtml(value).replaceAll("'", '&#39;').replaceAll('\r', '&#13;');
}

function renderClassName(value: unknown): string | null {
  if (Array.isArray(value)) {
    const classes = value.filter((item): item is string => typeof item === 'string');
    return classes.length > 0 ? classes.join(' ') : null;
  }

  return typeof value === 'string' && value.length > 0 ? value : null;
}

function renderElementOpen(node: LowlightElement): string {
  const className = renderClassName(node.properties?.className);
  const classAttribute = className ? ` class="${escapeAttribute(className)}"` : '';
  return `<${node.tagName}${classAttribute}>`;
}

function isLowlightText(node: LowlightNode): node is LowlightText {
  return node.type === 'text';
}

function isLowlightElement(node: LowlightNode): node is LowlightElement {
  return node.type === 'element';
}

function renderLowlightLines(nodes: LowlightNode[]): string[] {
  const lines = [''];

  function append(value: string) {
    lines[lines.length - 1] += value;
  }

  function renderNode(node: LowlightNode, activeOpen: string, activeClose: string) {
    if (isLowlightText(node)) {
      const parts = node.value.replaceAll('\t', '    ').split('\n');

      for (let i = 0; i < parts.length; i++) {
        if (i > 0) {
          append(activeClose);
          lines.push(activeOpen);
        }
        append(escapeHtml(parts[i]));
      }
      return;
    }

    if (isLowlightElement(node)) {
      const open = renderElementOpen(node);
      const close = `</${node.tagName}>`;
      append(open);

      for (const child of node.children ?? []) {
        renderNode(child, `${activeOpen}${open}`, `${close}${activeClose}`);
      }

      append(close);
      return;
    }

    for (const child of 'children' in node ? (node.children ?? []) : []) {
      renderNode(child, activeOpen, activeClose);
    }
  }

  for (const node of nodes) {
    renderNode(node, '', '');
  }

  return lines;
}

function renderPlainCodeLines(code: string): string[] {
  return code.replaceAll('\t', '    ').split('\n').map(escapeHtml);
}

function renderCodeCopyButton(): string {
  const label = escapeAttribute(m('common.copy_to_clipboard'));
  return `<button type="button" class="markdown-code-copy copy-feedback attachment-action-button" data-markdown-copy aria-label="${label}" title="${label}"><span data-copy-icon class="iconify icon-[uil--copy] text-sm" aria-hidden="true"></span><span data-copy-check class="iconify icon-[uil--check] text-sm text-action" aria-hidden="true"></span></button>`;
}

type ArtifactPreview = {
  available: boolean;
  presentation: ArtifactFence['presentation'];
  content?: string;
};

/** Visual-only frames retain raw source for rendering and failure recovery, without code UI. */
function renderCodeFrame(code: string, language: string, artifact?: ArtifactPreview): string {
  const visual = artifact?.available && artifact.presentation === 'visual';
  const attributes = artifact
    ? ` data-artifact="${language}" data-presentation="${visual ? 'visual' : 'code'}"`
    : '';
  const content = visual
    ? `<div data-code-panel="render">${artifact.content ?? ''}</div>`
    : renderCodeFrameContents(code, language, artifact);
  // Code frames are preview frames. A source/render tab list groups two of the
  // three preview actions, so the frame states the count that sizes the pill.
  // Visual frames keep it for their source fallback.
  const count = artifact ? ' style="--preview-actions-count:3"' : '';
  return `<div class="markdown-code-frame group/preview relative"${count}${attributes}${visual ? ` data-artifact-source="${escapeAttribute(code)}"` : ''}>${content}</div>\n`;
}

/** Source fallback markup for the audited MarkdownHtml sink, built only after a visual fails. */
export function renderArtifactFallback(code: string, language: string): string {
  return renderCodeFrameContents(code, language, { available: false, presentation: 'code' });
}

function renderCodeFrameContents(
  code: string,
  language: string,
  artifact?: ArtifactPreview
): string {
  const sourceLabel = escapeAttribute(m('common.code_source'));
  const renderLabel = escapeAttribute(m('common.code_render'));
  const tabs = artifact
    ? `<div role="tablist" aria-label="${escapeAttribute(language)}"><button type="button" role="tab" class="attachment-action-button" data-code-tab="source" aria-label="${sourceLabel}" title="${sourceLabel}" aria-selected="true" tabindex="0"><span class="iconify icon-[uil--brackets-curly] text-sm" aria-hidden="true"></span></button><button type="button" role="tab" class="attachment-action-button" data-code-tab="render" aria-label="${renderLabel}" title="${renderLabel}" aria-selected="false" tabindex="-1"${artifact.available ? '' : ' disabled'}><span class="iconify icon-[uil--eye] text-sm" aria-hidden="true"></span></button></div>`
    : '';
  // The preview header holds the language label and the preview actions.
  return `<div class="markdown-code-header preview-header"><span class="markdown-code-language">${escapeHtml(language)}</span></div><div class="preview-actions">${tabs}${renderCodeCopyButton()}</div><div data-code-panel="source">${renderCodeFence(code, language)}</div>${artifact ? `<div data-code-panel="render" hidden>${artifact.content ?? ''}</div><p class="markdown-code-error" role="status"${artifact.available ? ' hidden' : ''}>${escapeHtml(m('common.code_render_failed'))}</p>` : ''}`;
}

function renderCodeFence(code: string, rawLanguage: string): string {
  const displayLanguage = normalizeCodeLanguage(rawLanguage);
  const resolvedLanguage = codeHighlighting?.resolveCodeLanguage(displayLanguage);
  const displayCode = code.replace(/\r?\n$/, '');
  const lines =
    resolvedLanguage && codeHighlighting?.lowlight.registered(displayLanguage)
      ? renderLowlightLines(
          (
            codeHighlighting.lowlight.highlight(displayLanguage, displayCode) as {
              children: LowlightNode[];
            }
          ).children
        )
      : resolvedLanguage && codeHighlighting?.lowlight.registered(resolvedLanguage)
        ? renderLowlightLines(
            (
              codeHighlighting.lowlight.highlight(resolvedLanguage, displayCode) as {
                children: LowlightNode[];
              }
            ).children
          )
        : renderPlainCodeLines(displayCode);
  const lineHtml = lines
    .map(
      (line, index) =>
        `<span class="line"><span class="markdown-code-line-number" data-line="${index + 1}" aria-hidden="true"></span>${line}</span>`
    )
    .join('');

  // Copy the parser's code content before display-only newline and tab changes.
  return `<pre class="hljs markdown-code" data-language="${escapeAttribute(displayLanguage)}" data-copy-source="${escapeAttribute(code)}" style="--code-line-digits:${String(lines.length).length}"><code class="language-${escapeAttribute(displayLanguage)}" tabindex="0">${lineHtml}</code></pre>`;
}

function normalizeCodeLanguage(language: string | null | undefined): string {
  const token = language
    ?.trim()
    .toLowerCase()
    .match(/[a-z0-9+#_.-]+/)?.[0];
  return token || 'text';
}

/** Emit a normal fence token so links, mentions and emoji stay literal. */
const compactFence: MarkdownBlockRule = (state, start, end, silent) => {
  if (state.sCount[start] - state.blkIndent >= 4) return false;
  if (!opensCompactFence(getBlockLine(state, start))) return false;
  if (silent) return true;
  let next = start;
  let closed = false;
  while (next < end) {
    if (state.sCount[next] < state.blkIndent && !state.isEmpty(next)) break;
    const line = state.src.slice(state.bMarks[next], state.eMarks[next]);
    next++;
    if (closesCompactFence(line)) {
      closed = true;
      break;
    }
  }
  const token = state.push('fence', 'code', 0);
  token.markup = '```';
  token.map = [start, next];
  token.content = state.getLines(start, next, state.sCount[start], false).slice(3);
  if (closed) token.content = token.content.replace(/```[ \t]*$/, '');
  state.line = next;
  return true;
};

function isLineBreakToken(token: Token): boolean {
  return token.type === 'softbreak' || token.type === 'hardbreak';
}

function isWhitespaceOnlyInlineSegment(tokens: Token[]): boolean {
  return tokens.every((token) => {
    if (token.type === 'text' || token.type === 'text_special') {
      return token.content.trim().length === 0;
    }
    return token.type.endsWith('_open') || token.type.endsWith('_close');
  });
}

function lineAfterBreakIsWhitespaceOnly(tokens: Token[], idx: number): boolean {
  let lineEnd = idx + 1;
  while (lineEnd < tokens.length && !isLineBreakToken(tokens[lineEnd])) lineEnd++;
  return isWhitespaceOnlyInlineSegment(tokens.slice(idx + 1, lineEnd));
}

function renderChatLineBreak(tokens: Token[], idx: number): string {
  return lineAfterBreakIsWhitespaceOnly(tokens, idx) ? '' : '<br>\n';
}

function renderParagraphOpen(tokens: Token[], idx: number): string {
  if (tokens[idx].hidden) return '<span class="list-item-content">';
  return tokens[idx].attrGet('class') === 'emoji-only' ? '<p class="emoji-only">' : '<p>';
}

function renderParagraphClose(tokens: Token[], idx: number): string {
  return tokens[idx].hidden ? '</span>\n' : '</p>\n';
}

function normalizeInlineNonBreakingSpaces(state: StateCore): void {
  for (let i = 0; i < state.tokens.length; i++) {
    const token = state.tokens[i];
    if (token.type !== 'inline') continue;
    for (const child of token.children ?? []) {
      if (child.type === 'text' || child.type === 'text_special') {
        child.content = child.content.replaceAll('\u00A0', ' ');
      }
    }
    if (isWhitespaceOnlyInlineSegment(token.children ?? [])) {
      if (state.tokens[i - 1]?.type === 'paragraph_open') state.tokens[i - 1].hidden = true;
      if (state.tokens[i + 1]?.type === 'paragraph_close') state.tokens[i + 1].hidden = true;
    }
  }
}

/** Resolve only parsed fences. Guesses belong to this render, never to the message. */
async function prepareFences(tokens: Token[]): Promise<void> {
  const fences = tokens.filter((token) => token.type === 'fence');
  if (!fences.length) return;
  const highlighting = (codeHighlighting ??= await import('$lib/codeHighlighting'));
  await Promise.all(
    fences.map(async (token) => {
      if (!token.info.trim())
        token.info = (await highlighting.detectCodeLanguage(token.content)) ?? '';
      await highlighting.ensureCodeLanguageLoaded(token.info);
    })
  );
}

/**
 * Initialize the markdown-it instance.
 * Called once on first render.
 */
function initialize(): void {
  if (md) return;

  md = new MarkdownIt({
    html: false, // Disable HTML tags in source
    linkify: true, // Auto-convert URLs to links
    breaks: true // Convert \n to <br>
  });

  configureMarkdownLinks(md);
  md.block.ruler.before('fence', 'compactFence', compactFence, {
    alt: ['paragraph', 'reference', 'blockquote', 'list']
  });

  // markdown-it pads short table rows to the header width. Without a guard, a
  // tiny table source can therefore expand into hundreds of thousands of DOM
  // nodes. Resolve the built-in rule through the public ruler API, then bound
  // it before token allocation while preserving its normal parsing behavior.
  const tableRules = new MarkdownIt().block.ruler;
  tableRules.enableOnly(['table']);
  const tableRule = tableRules.getRules('')[0] as MarkdownBlockRule | undefined;
  if (!tableRule) throw new Error('markdown-it table rule is unavailable');
  md.block.ruler.at('table', boundedTableRule(tableRule), {
    alt: ['paragraph', 'reference']
  });

  // Disable unwanted syntax - only keep what we explicitly want
  md.disable([...DISABLED_RULES]);

  // Named footnotes share the normal block and inline formatting rules.
  // Keep Pandoc's inline-note extension disabled so renderInlineMarkdown
  // cannot emit references without a corresponding footnote section.
  md.use(footnotePlugin);
  md.disable('footnote_inline');
  const renderFootnoteOpen = md.renderer.rules.footnote_open!;
  md.renderer.rules.footnote_open = (tokens, idx, options, env, self) =>
    renderFootnoteOpen(tokens, idx, options, env, self).replace(
      'class="footnote-item"',
      'class="footnote-item" tabindex="-1"'
    );

  // Restrict `*` and `_` emphasis to word boundaries. Prevents intraword
  // emphasis (e.g. `snake_case`, `foo*bar*baz`) and emphasis between
  // punctuation (e.g. the underscores in `¯\_(ツ)_/¯`) from being parsed
  // as italics. Inserted before the `emphasis` rule so non-boundary marker
  // runs are consumed as literal text.
  md.inline.ruler.before('emphasis', 'word_boundary_emphasis', wordBoundaryEmphasis);

  // Reuse emphasis parsing so code, link destinations, and literal marker runs
  // stay untouched. Only paired double underscores change their rendered tag.
  for (const type of ['strong_open', 'strong_close']) {
    md.renderer.rules[type] = (tokens, index, options, _env, self) => {
      if (tokens[index].markup === '__') tokens[index].tag = 'u';
      return self.renderToken(tokens, index, options);
    };
  }

  // CommonMark decodes entities in prose but leaves them literal in code. Turn
  // decoded NBSPs into collapsible spaces only in ordinary inline text so long
  // `&nbsp;` runs cannot create giant blank message rows without corrupting
  // code samples that intentionally contain the entity source.
  md.core.ruler.after('inline', 'normalize_non_breaking_spaces', normalizeInlineNonBreakingSpaces);
  // Recognize @mentions in the token tree after linkify, so URLs, links,
  // code, and blockquotes keep their text. See `$lib/markdownMentions`.
  md.use(mentionPlugin);
  md.use(emojiPlugin);
  md.renderer.rules.fence = (tokens, index, _options, env) => {
    const token = tokens[index];
    const hint = parseArtifactFence(token.info);
    const language = normalizeCodeLanguage(token.info);
    if (!hint) return renderCodeFrame(token.content, language);
    const { presentation } = hint;
    if (language === 'mermaid') {
      const count = (env[mermaidPreviewCountKey] as number | undefined) ?? 0;
      const available = count < MAX_MERMAID_PREVIEWS && isMermaidSourceAllowed(token.content);
      if (available) env[mermaidPreviewCountKey] = count + 1;
      return renderCodeFrame(token.content, language, { available, presentation });
    }
    // SVG stays an image resource, never inline HTML, an object, or an iframe.
    if (language === 'svg') {
      const count = (env[svgPreviewCountKey] as number | undefined) ?? 0;
      const available = count < MAX_SVG_PREVIEWS && token.content.length <= MAX_SVG_SOURCE_LENGTH;
      if (available) env[svgPreviewCountKey] = count + 1;
      return renderCodeFrame(token.content, language, { available, presentation });
    }
    const art: string | undefined = env[ansiArtKey]?.get(token);
    return renderCodeFrame(token.content, language, {
      available: art !== undefined,
      presentation,
      content:
        art === undefined
          ? ''
          : `<pre class="markdown-code markdown-ansi"><code tabindex="0">${art}</code></pre>`
    });
  };
  md.renderer.rules.softbreak = renderChatLineBreak;
  md.renderer.rules.hardbreak = renderChatLineBreak;
  md.renderer.rules.table_open = () => '<div class="table-scroll" tabindex="0"><table>\n';
  md.renderer.rules.table_close = () => '</table></div>\n';
  // Markdown-it hides paragraph tags in tight lists. Keep their inline content
  // grouped so ordered-list grid markers do not turn each inline element into
  // a separate grid row.
  md.renderer.rules.paragraph_open = renderParagraphOpen;
  md.renderer.rules.paragraph_close = renderParagraphClose;
  md.renderer.rules.code_block = (tokens, idx) => {
    const code = tokens[idx].content;
    return renderCodeFrame(code, 'text');
  };

  // Customize link rendering for security
  const defaultLinkRender =
    md.renderer.rules.link_open ||
    function (tokens, idx, options, _env, self) {
      return self.renderToken(tokens, idx, options);
    };

  md.renderer.rules.link_open = function (tokens, idx, options, env, self) {
    const token = tokens[idx];
    const hrefIndex = token.attrIndex('href');
    if (hrefIndex >= 0) {
      const href = token.attrs![hrefIndex][1];
      if (!/^mailto:/i.test(href)) {
        const target = renderedLinkTarget(href);
        token.attrSet('data-content-href', href);
        if (token.markup === 'linkify' || token.markup === 'autolink') {
          token.attrSet('data-entity-autolink', '');
        }
        token.attrSet('href', target.href);
        if (target.target) token.attrSet('target', target.target);
        if (target.rel) token.attrSet('rel', target.rel);
      }
    }

    return defaultLinkRender(tokens, idx, options, env, self);
  };
}

/**
 * Renders inline formatting and safe links on one line, without block markup.
 * `@handle` stays plain text.
 */
export function renderInlineMarkdown(
  body: string,
  { customEmojis = false }: Pick<RenderMarkdownOptions, 'customEmojis'> = {}
): string {
  initialize();
  return md!.renderInline(body.replace(/[\r\n]+/g, ' '), { customEmojis });
}

/**
 * Returns the `@handle` mentions of a message body, deduplicated, in order of
 * appearance. The renderer parses the body with the same rules, so these are
 * exactly the mention candidates that `renderMarkdown` emits with
 * `{ mentions: true }`.
 */
export function extractMarkdownMentions(body: string): string[] {
  if (!body.includes('@')) return [];
  initialize();
  return collectMentionHandles(md!.parse(body, { [MENTIONS_ENV_KEY]: true }));
}

/** Options for {@link renderMarkdown}. */
export type RenderMarkdownOptions = {
  /**
   * Marks `@handle` mentions as unresolved candidates for
   * `resolveRenderedMentions` in `$lib/mentions`. Only message bodies have
   * mentions; the default leaves `@handle` as plain text.
   */
  mentions?: boolean;
  /** Mark possible server emoji for live resolution in MarkdownHtml. */
  customEmojis?: boolean;
  /** Size emoji in chat messages only, never profile text or previews. */
  messageEmojiSizes?: boolean;
};

/**
 * Renders markdown to HTML.
 */
export async function renderMarkdown(
  body: string,
  { mentions = false, customEmojis = false, messageEmojiSizes = false }: RenderMarkdownOptions = {}
): Promise<string> {
  try {
    initialize();

    const env = {
      customEmojis,
      messageEmojiSizes,
      [MENTIONS_ENV_KEY]: mentions,
      [ansiArtKey]: new Map<Token, string>()
    };
    const tokens = md!.parse(body, env);
    await prepareFences(tokens);
    // Work from parsed fences so quoted/list blocks work and inline examples do
    // not load the terminal parser. Keep the results local to this render call.
    const fences = tokens.filter(
      (token) => token.type === 'fence' && parseArtifactFence(token.info)?.language === 'ansi'
    );
    if (fences.length) {
      const { renderAnsiArt, MAX_SOURCE_LENGTH } = await import('$lib/ansiArt');
      const sourceEndings = body.match(/\r\n|\r|\n/g) ?? [];
      for (const token of fences) {
        // Markdown normalizes CR to LF. In a terminal, a bare CR moves to
        // column one without changing the row. Token maps count source lines,
        // including those split by CR, so restore their original separators.
        let line = (token.map?.[0] ?? 0) + 1;
        token.content = token.content.replace(/\n/g, () => sourceEndings[line++] ?? '\n');
      }
      for (const token of fences.slice(0, MAX_ANSI_BLOCKS)) {
        if (token.content.length > MAX_SOURCE_LENGTH) continue;
        env[ansiArtKey].set(token, await renderAnsiArt(token.content));
      }
    }
    return md!.renderer.render(tokens, md!.options, env);
  } catch (err) {
    console.error('[Markdown] renderMarkdown failed:', err, { bodyLength: body.length });
    throw err;
  }
}
