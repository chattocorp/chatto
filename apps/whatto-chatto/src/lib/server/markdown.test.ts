import { describe, expect, it } from 'vitest';
import { render, renderInline, resolveHref, type RenderContext } from './markdown';

const ctx: RenderContext = {
  source: 'docs/adr/ADR-033-event-sourced-state.md',
  recordIds: new Set(['ADR-033', 'ADR-034', 'FDR-045'])
};

describe('resolveHref', () => {
  it('sends a record file to its page and keeps the anchor', () => {
    expect(resolveHref('ADR-034-single-event-stream.md#subject-layout', ctx)).toBe(
      '/records/ADR-034#subject-layout'
    );
    expect(resolveHref('../fdr/FDR-045-realtime-event-stream.md', ctx)).toBe('/records/FDR-045');
  });

  it('sends the glossary and the indexes to their pages', () => {
    expect(resolveHref('../GLOSSARY.md#backend', ctx)).toBe('/glossary#backend');
    expect(resolveHref('INDEX.md', ctx)).toBe('/records');
  });

  it('sends other repository files to GitHub', () => {
    expect(resolveHref('../../cli/internal/core/core.go', ctx)).toBe(
      'https://github.com/chattocorp/chatto/blob/main/cli/internal/core/core.go'
    );
  });

  it('does not send the record of another product to a Chatto record', () => {
    expect(resolveHref('../../authling/docs/adr/ADR-033-other.md', ctx)).toBe(
      'https://github.com/chattocorp/chatto/blob/main/authling/docs/adr/ADR-033-other.md'
    );
  });

  it('sends a repo: link to GitHub', () => {
    expect(resolveHref('repo:pkg/events/README.md', ctx)).toBe(
      'https://github.com/chattocorp/chatto/blob/main/pkg/events/README.md'
    );
  });

  it('keeps absolute URLs, anchors, and root-relative paths', () => {
    for (const href of [
      'https://nats.io/',
      '#decision',
      '/chat/example.com/room',
      'mailto:a@b.c'
    ]) {
      expect(resolveHref(href, ctx)).toBe(href);
    }
  });
});

describe('render', () => {
  it('makes a link of a record ID in plain text', () => {
    expect(renderInline('See ADR-034 and ADR-999.', ctx)).toBe(
      'See <a href="/records/ADR-034">ADR-034</a> and ADR-999.'
    );
  });

  it('leaves a record ID in a link or in code as it is', () => {
    expect(renderInline('[ADR-034 here](https://example.com) and `ADR-034`', ctx)).toBe(
      '<a href="https://example.com">ADR-034 here</a> and <code>ADR-034</code>'
    );
  });

  it('gives headings IDs and lists the second-level headings', () => {
    const { html, headings } = render('## Why `EVT`?\n\n### Detail\n\n## Why `EVT`?\n', ctx);
    expect(headings).toEqual([
      { id: 'why-evt', text: 'Why EVT?' },
      { id: 'why-evt-1', text: 'Why EVT?' }
    ]);
    expect(html).toContain('<h3 id="detail">');
  });

  it('does not pass raw HTML through', () => {
    expect(render('<script>alert(1)</script>', ctx).html).not.toContain('<script>');
  });

  it('highlights a code block in a loaded language with light and dark colours', () => {
    const html = render('```proto\nmessage A { string x = 1; }\n```', ctx).html;
    expect(html).toContain('class="shiki');
    expect(html).toContain('--shiki-light:');
    expect(html).toContain('--shiki-dark:');
    expect(render('```sh\necho hi\n```', ctx).html).toContain('class="shiki');
  });

  it('writes a plain, escaped block for another language', () => {
    const html = render('```text\n<b>plain</b>\n```', ctx).html;
    expect(html).not.toContain('shiki');
    expect(html).toContain('&lt;b&gt;plain&lt;/b&gt;');
  });
});
