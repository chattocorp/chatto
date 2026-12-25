/** Render emoji shortcodes in parsed prose without changing the message source. */
import type MarkdownIt from 'markdown-it';
import type StateCore from 'markdown-it/lib/rules_core/state_core.mjs';
import type Token from 'markdown-it/lib/token.mjs';
import {
  hasCustomEmojiSyntax,
  emojiNameFromUnicode,
  emojiShortcodes
} from '@chatto/client/messaging/emojiShortcodes';
import { MENTION_TOKEN_TYPE } from './markdownMentions';

/** Appends shortcode and text tokens directly; unknown names stay literal. */
function appendEmojiText(state: StateCore, token: Token, previous: string, result: Token[]): void {
  let start = 0;

  function appendText(end: number) {
    if (end === start) return;
    const text = new state.Token('text', '', 0);
    text.content = token.content.slice(start, end);
    text.level = token.level;
    result.push(text);
  }

  for (const match of emojiShortcodes(previous + token.content)) {
    // The preceding character checks the boundary; it is not part of this token.
    if (match.start < previous.length) continue;
    const resolution = match.resolution;
    if (
      resolution.kind === 'unknown' &&
      (!state.env.customEmojis || !hasCustomEmojiSyntax(resolution.name))
    )
      continue;
    const matchStart = match.start - previous.length;
    const matchEnd = match.end - previous.length;
    appendText(matchStart);
    const emoji = new state.Token(
      resolution.kind === 'unicode' ? 'emoji_shortcode' : 'custom_emoji',
      '',
      0
    );
    emoji.content = resolution.kind === 'unicode' ? resolution.emoji : resolution.name;
    emoji.markup = token.content.slice(matchStart, matchEnd);
    emoji.level = token.level;
    result.push(emoji);
    start = matchEnd;
  }

  if (start === 0) result.push(token);
  else appendText(token.content.length);
}

/**
 * Processes text after linkification and entity decoding. Code has separate
 * tokens. Automatic link labels retain the URL; explicit link labels can
 * contain emoji, but their destinations and titles are never processed.
 */
function emojiCoreRule(state: StateCore): void {
  for (const token of state.tokens) {
    if (token.type !== 'inline' || !token.children) continue;
    const children: Token[] = [];
    let automaticLink = false;
    // Mentions and linkified URLs preserve source characters. Their token
    // boundaries must not permit conversion in `@alice:wave:` or `example.com:wave:`.
    let previous = '';
    for (const child of token.children) {
      if (child.type === 'link_open') automaticLink = child.info === 'auto';
      if (child.type === 'link_close') automaticLink = false;
      if (child.type === 'text' && !automaticLink && child.content.includes(':')) {
        appendEmojiText(state, child, previous, children);
      } else {
        children.push(child);
      }
      if (child.type === 'text' || child.type === MENTION_TOKEN_TYPE) {
        // Keep the final Unicode code point; a line break is also a boundary.
        previous = child.content.match(/.$/u)?.[0] ?? '';
      } else if (child.markup !== 'linkify') {
        previous = '';
      }
    }
    token.children = children;
  }
}

const graphemes = new Intl.Segmenter(undefined, { granularity: 'grapheme' });

/** Keep a family, flag, keycap or skin-tone sequence in one span. */
function* splitGlyphs(state: StateCore, token: Token) {
  if (token.type !== 'text' || !/[\p{Emoji_Presentation}\uFE0F\u20e3]/u.test(token.content)) {
    yield token;
    return;
  }
  let start = 0;
  function part(type: string, content: string) {
    const item = new state.Token(type, '', 0);
    item.level = token.level;
    item.content = content;
    return item;
  }
  for (const { segment, index } of graphemes.segment(token.content)) {
    if (!emojiNameFromUnicode(segment) && !/^\p{Emoji_Presentation}[^\uFE0E]*$/u.test(segment))
      continue;
    if (index > start) yield part('text', token.content.slice(start, index));
    yield part('emoji_shortcode', segment);
    start = index + segment.length;
  }
  if (start < token.content.length) yield part('text', token.content.slice(start));
}

/** Only plain message paragraphs qualify. Catalogue resolution can change after parsing. */
function sizeMessageEmoji(state: StateCore) {
  if (!state.env.messageEmojiSizes) return;
  let count = 0;
  let plain = true;
  for (const block of state.tokens) {
    if (block.type === 'paragraph_open' || block.type === 'paragraph_close') continue;
    if (block.type !== 'inline' || !block.children) {
      plain = false;
      continue;
    }
    const children: Token[] = [];
    for (const child of block.children) {
      for (const token of splitGlyphs(state, child)) {
        children.push(token);
        if (token.type === 'emoji_shortcode' || token.type === 'custom_emoji') count++;
        else if (
          token.type === 'text'
            ? token.content.trim()
            : token.type !== 'softbreak' && token.type !== 'hardbreak'
        )
          plain = false;
      }
    }
    block.children = children;
  }
  if (plain && count > 0 && count < 10) {
    for (const block of state.tokens)
      if (block.type === 'paragraph_open') block.attrSet('class', 'emoji-only');
  }
}

/** Adds built-in emoji rendering to full and inline Markdown surfaces. */
export function emojiPlugin(md: MarkdownIt): void {
  md.core.ruler.after('text_join', 'emoji_shortcode', emojiCoreRule);
  md.core.ruler.after('emoji_shortcode', 'message_emoji_sizes', sizeMessageEmoji);
  // Keep the original text until the owning server's catalogue is ready.
  md.renderer.rules.custom_emoji = (tokens, index) => {
    const name = md.utils.escapeHtml(tokens[index].content);
    return `<span data-custom-emoji="${name}">:${name}:</span>`;
  };
  md.renderer.rules.emoji_shortcode = (tokens, index, _options, env) => {
    const glyph = md.utils.escapeHtml(tokens[index].content);
    return env.messageEmojiSizes ? `<span class="message-emoji">${glyph}</span>` : glyph;
  };
}
