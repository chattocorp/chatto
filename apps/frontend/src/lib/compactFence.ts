/** Chatto's compact extension to Markdown. The host parser owns containers,
 * indentation, ordinary info strings and longer fences. */
import MarkdownIt from 'markdown-it';
import type StateBlock from 'markdown-it/lib/rules_block/state_block.mjs';

/** Offsets in the original source, before expanding a compact block for editing. */
export type CompactFence = {
  from: number;
  close: number;
  nested: boolean;
  info: string;
  code: string;
};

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
  // A complete span followed by prose belongs to the inline parser.
  if (opening.indexOf('```') !== opening.lastIndexOf('```')) return false;
  if (opening.includes('```') && !/[^`]```[ \t]*$/.test(opening)) return false;
  for (let line = start; line < end; line++) {
    if (state.sCount[line] < state.blkIndent && !state.isEmpty(line)) return false;
    const text = line === start ? opening : state.src.slice(state.bMarks[line], state.eMarks[line]);
    if (/^\s*`{3,}\s*$/.test(text)) return false;
    if (!/[^`]```[ \t]*$/.test(text)) continue;
    if (line > start && text.indexOf('```') !== text.lastIndexOf('```')) continue;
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
    token.meta = { from, close, nested: token.level > 0, info, code } satisfies CompactFence;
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

/** Return the exclusive end line of each fence, including list and quote
 * containers. Reuse these ranges when protecting code during visual edits. */
export function fenceLines(source: string): Map<number, number> {
  const ranges = new Map<number, number>();
  if (source.includes('```') || source.includes('~~~')) {
    for (const token of blocks.parse(source, {})) {
      if (token.type === 'fence' && token.map) ranges.set(token.map[0], token.map[1]);
    }
  }
  return ranges;
}

/** Tiptap's ordered-list tokenizer removes the marker width without its
 * following space. Remove that one space from continuation lines only in
 * the parser input, or every visual edit adds one space to the code. */
export function prepareOrderedCode(source: string): string[] {
  if (!/^\s*\d+[.)] /m.test(source) || !source.includes('```')) return [source];
  const lines = source.split('\n');
  const containers: string[] = [];
  const boundaries: number[] = [];
  let listEnd = 0;

  for (const token of blocks.parse(source, {})) {
    if (token.level === 0 && token.type === 'ordered_list_open') listEnd = token.map?.[1] ?? 0;
    if (token.nesting === 1) containers.push(token.type);
    if (token.nesting === -1) containers.pop();
    if (token.type !== 'fence' || !token.map || containers.at(-2) !== 'ordered_list_open') continue;
    const [start, end] = token.map;
    for (let i = start + 1; i < end; i++) lines[i] = lines[i].replace(/^ /, '');
    // Tiptap's nested list lexer can consume the following paragraph.
    // Parse the rest in a fresh lexer at the host parser's list boundary.
    if (
      containers[0] === 'ordered_list_open' &&
      listEnd !== boundaries.at(-1) &&
      listEnd < lines.length
    ) {
      boundaries.push(listEnd);
    }
  }
  let from = 0;
  return [...boundaries, lines.length].map((end) => {
    const part = lines.slice(from, end).join('\n');
    from = end;
    return part;
  });
}

/** Expand from the end so earlier offsets stay valid. Repeat the quote or
 * list indentation on every new line for Tiptap's Markdown parser. */
export function expandCompactFences(source: string): string {
  // markdown-it reports offsets after normalising line endings.
  source = source.replace(/\r\n?/g, '\n');
  for (const fence of findCompactFences(source).reverse()) {
    const prefix = source.slice(source.lastIndexOf('\n', fence.from - 1) + 1, fence.from);
    const indentOnly = !fence.nested && !prefix.trim();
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
