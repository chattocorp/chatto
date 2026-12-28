/** Chatto's compact extension to Markdown. The host parser owns containers,
 * indentation, ordinary info strings and longer fences. */
import MarkdownIt from 'markdown-it';
import type StateBlock from 'markdown-it/lib/rules_block/state_block.mjs';

/** Offsets in the original source, before expanding a compact block for editing. */
export type CompactFence = { from: number; close: number; info: string; code: string };

/** Only an attached closer opts into the shorthand. A normal closing line
 * leaves even complex info strings to the library. */
function compactFence(state: StateBlock, start: number, end: number, silent: boolean): boolean {
  const from = state.bMarks[start] + state.tShift[start];
  if (
    state.sCount[start] - state.blkIndent >= 4 ||
    !state.src.startsWith('```', from) ||
    state.src[from + 3] === '`'
  )
    return false;
  const opening = state.src.slice(from + 3, state.eMarks[start]);
  for (let line = start; line < end; line++) {
    if (state.sCount[line] < state.blkIndent && !state.isEmpty(line)) return false;
    const text = line === start ? opening : state.src.slice(state.bMarks[line], state.eMarks[line]);
    if (/^\s*`{3,}\s*$/.test(text)) return false;
    if (!/[^`]```[ \t]*$/.test(text)) continue;
    if (silent) return true;
    const close = state.eMarks[line] - text.length + text.lastIndexOf('```');
    const hasHeader = line > start && /^[\w+#.-]*(?:\s+rendered)?$/i.test(opening.trim());
    const info = hasHeader ? opening.trim() : '';
    const content = state.getLines(start, line + 1, state.sCount[start], false);
    const code = content.slice(
      hasHeader ? content.indexOf('\n') + 1 : 3,
      content.lastIndexOf('```')
    );
    const token = state.push('fence', 'code', 0);
    token.markup = '```';
    token.info = info;
    token.content = code;
    token.map = [start, line + 1];
    token.meta = { from, close, info, code } satisfies CompactFence;
    state.line = line + 1;
    return true;
  }
  return false;
}

/** Install before the ordinary fence rule, including paragraph interruption. */
export function compactFences(md: MarkdownIt): void {
  md.block.ruler.before('fence', 'compactFence', compactFence, {
    alt: ['paragraph', 'reference', 'blockquote', 'list']
  });
}

const blocks = new MarkdownIt('zero')
  .enable(['fence', 'code', 'blockquote', 'list'])
  .use(compactFences);

/** Let markdown-it find the same boundaries for Lezer and Tiptap. */
export function findCompactFences(source: string): CompactFence[] {
  if (!source.includes('```')) return [];
  return blocks
    .parse(source, {})
    .flatMap((token) => (token.type === 'fence' && token.meta ? [token.meta as CompactFence] : []));
}

/** Expand from the end so earlier offsets stay valid. Repeat the quote or
 * list indentation on every new line for Tiptap's Markdown parser. */
export function expandCompactFences(source: string): string {
  for (const fence of findCompactFences(source).reverse()) {
    const prefix = source.slice(source.lastIndexOf('\n', fence.from - 1) + 1, fence.from);
    const indentOnly = !prefix.trim();
    const continuation = indentOnly
      ? ''
      : prefix.replace(/(?:[-+*]|\d+[.)])(?=\s)/g, (marker) => ' '.repeat(marker.length));
    const expanded = ['```' + fence.info, ...fence.code.split('\n'), '```'].join(
      '\n' + continuation
    );
    source =
      source.slice(0, indentOnly ? fence.from - prefix.length : fence.from) +
      expanded +
      source.slice(fence.close + 3);
  }
  return source;
}
