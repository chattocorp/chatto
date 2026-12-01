// Syntax highlighting of code blocks at build time, with Shiki. The output has
// no colour of its own: each token carries a light and a dark colour as CSS
// variables, and `src/app.css` selects one with the colour scheme.
import { createHighlighterCoreSync } from 'shiki/core';
import { createJavaScriptRegexEngine } from 'shiki/engine/javascript';
import go from 'shiki/langs/go.mjs';
import json from 'shiki/langs/json.mjs';
import proto from 'shiki/langs/proto.mjs';
import shellscript from 'shiki/langs/shellscript.mjs';
import typescript from 'shiki/langs/typescript.mjs';
import yaml from 'shiki/langs/yaml.mjs';
import dark from 'shiki/themes/github-dark-default.mjs';
import light from 'shiki/themes/github-light-default.mjs';

// The JavaScript engine is synchronous, so Markdown rendering stays
// synchronous. Add a language here when a page needs it.
const highlighter = createHighlighterCoreSync({
  themes: [light, dark],
  langs: [go, json, proto, shellscript, typescript, yaml],
  engine: createJavaScriptRegexEngine()
});

/**
 * Returns the highlighted `<pre>` element of a code block, or an empty string
 * when the language is not loaded. Markdown-it then writes a plain block.
 */
export function highlight(code: string, lang: string): string {
  if (!lang || !highlighter.getLoadedLanguages().includes(lang)) return '';
  return highlighter.codeToHtml(code, {
    lang,
    themes: { light: 'github-light-default', dark: 'github-dark-default' },
    defaultColor: false
  });
}
