// Markdown to HTML at build time. Links between the files of the repository
// become links of the site or links to GitHub, and a record ID in plain text
// ("ADR-033") becomes a link to that record.
import MarkdownIt from 'markdown-it';
import type StateCore from 'markdown-it/lib/rules_core/state_core.mjs';
import type Token from 'markdown-it/lib/token.mjs';
import { posix } from 'node:path';
import { REPO_BLOB } from '../site';
import { slug } from '../slug';
import { highlight } from './highlight';

/** A heading of a rendered document, for the "On this page" list. */
export interface Heading {
  id: string;
  text: string;
}

/** A rendered Markdown document. */
export interface Rendered {
  html: string;
  /** The second-level headings, in document order. */
  headings: Heading[];
}

/** What the renderer must know about the document and the site. */
export interface RenderContext {
  /** The path of the Markdown file from the repository root, for example `docs/adr/ADR-001-x.md`. */
  source: string;
  /** The IDs of the records that have a page. Only these become links. */
  recordIds: ReadonlySet<string>;
}

interface Env extends RenderContext {
  headings: Heading[];
  slugs: Map<string, number>;
}

/** The scheme of a link to a path from the repository root. */
export const REPO_SCHEME = 'repo:';
const RECORD_FILE = /^docs\/(?:adr|fdr)\/((?:ADR|FDR)-\d+)[^/]*\.md$/;
const RECORD_ID = /(?<![\w/-])((?:ADR|FDR)-\d{3})(?![\w-])/g;

/**
 * Converts a link target of a Markdown file in the repository to a link target
 * of the site.
 *
 * - A record goes to its page, and the glossary and the record indexes go to
 *   their pages.
 * - Another file or directory of the repository goes to GitHub.
 * - `repo:` and a path from the repository root also goes to GitHub. The
 *   pages that this app owns use it, because they are not in `docs/`.
 * - An absolute URL, an anchor, and a root-relative path do not change.
 */
export function resolveHref(href: string, ctx: RenderContext): string {
  if (href.startsWith(REPO_SCHEME)) return `${REPO_BLOB}/${href.slice(REPO_SCHEME.length)}`;
  if (/^([a-z][a-z0-9+.-]*:|#|\/)/i.test(href)) return href;
  const [path, anchor] = href.split('#', 2);
  const hash = anchor ? `#${anchor}` : '';
  const target = posix.normalize(posix.join(posix.dirname(ctx.source), path));
  if (target.startsWith('..')) return href;
  const record = target.match(RECORD_FILE)?.[1];
  if (record && ctx.recordIds.has(record)) return `/records/${record}${hash}`;
  if (target === 'docs/adr/INDEX.md' || target === 'docs/fdr/INDEX.md') return '/records';
  if (target === 'docs/GLOSSARY.md') return `/glossary${hash}`;
  return `${REPO_BLOB}/${target}${hash}`;
}

/** The text of an inline token without its markup. */
const plainText = (token: Token) =>
  (token.children ?? [])
    .filter((t) => t.type === 'text' || t.type === 'code_inline')
    .map((t) => t.content)
    .join('');

/** Gives each heading an ID and records the second-level headings. */
function headingIds(state: StateCore) {
  const env = state.env as Env;
  state.tokens.forEach((token, i) => {
    if (token.type !== 'heading_open') return;
    const text = plainText(state.tokens[i + 1]);
    const base = slug(text);
    const seen = env.slugs.get(base) ?? 0;
    env.slugs.set(base, seen + 1);
    const id = seen ? `${base}-${seen}` : base;
    token.attrSet('id', id);
    if (token.tag === 'h2') env.headings.push({ id, text });
  });
}

/** Makes a link of each record ID in plain text that is not in a link or in code. */
function recordLinks(state: StateCore) {
  const env = state.env as Env;
  for (const block of state.tokens) {
    if (block.type !== 'inline' || !block.children) continue;
    const out: Token[] = [];
    let depth = 0;
    for (const token of block.children) {
      if (token.type === 'link_open') depth++;
      if (token.type === 'link_close') depth--;
      if (token.type !== 'text' || depth > 0) {
        out.push(token);
        continue;
      }
      let last = 0;
      for (const match of token.content.matchAll(RECORD_ID)) {
        const id = match[1];
        if (!env.recordIds.has(id)) continue;
        const text = (content: string) =>
          Object.assign(new state.Token('text', '', 0), { content });
        if (match.index > last) out.push(text(token.content.slice(last, match.index)));
        const open = new state.Token('link_open', 'a', 1);
        open.attrSet('href', `/records/${id}`);
        out.push(open, text(id), new state.Token('link_close', 'a', -1));
        last = match.index + id.length;
      }
      if (last === 0) out.push(token);
      else if (last < token.content.length) {
        out.push(
          Object.assign(new state.Token('text', '', 0), { content: token.content.slice(last) })
        );
      }
    }
    block.children = out;
  }
}

const markdown = new MarkdownIt({ html: false, linkify: true, highlight });
markdown.core.ruler.push('heading_ids', headingIds);
markdown.core.ruler.push('record_links', recordLinks);

markdown.renderer.rules.link_open = (tokens, idx, options, env: Env, self) => {
  const token = tokens[idx];
  const href = token.attrGet('href');
  if (href) token.attrSet('href', resolveHref(href, env));
  return self.renderToken(tokens, idx, options);
};

// A wide table scrolls in its own box, not the page.
markdown.renderer.rules.table_open = () => '<div class="table-scroll"><table>\n';
markdown.renderer.rules.table_close = () => '</table></div>\n';

const env = (ctx: RenderContext): Env => ({ ...ctx, headings: [], slugs: new Map() });

/** Renders a Markdown document. */
export function render(text: string, ctx: RenderContext): Rendered {
  const state = env(ctx);
  return { html: markdown.render(text, state), headings: state.headings };
}

/** Renders one line of Markdown without a paragraph around it. */
export function renderInline(text: string, ctx: RenderContext): string {
  return markdown.renderInline(text, env(ctx));
}
