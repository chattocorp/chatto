import typescript from 'highlight.js/lib/languages/typescript';
import type { LanguageFn, Mode } from 'highlight.js';

/** Highlight Svelte fences with the bundled markup, script and style grammars. */
const svelte: LanguageFn = (hljs) => {
  // Keep rune names local to components and leave regular TypeScript unchanged.
  hljs.registerLanguage('svelte-script', () => {
    const script = typescript(hljs);
    script.contains.unshift({
      scope: 'built_in',
      match: /\$(?:state|derived|effect|props|bindable|inspect|host)\b/
    });
    return { ...script, aliases: [] };
  });
  // Only a brace outside a string or comment can close a template expression.
  // Nested objects and template substitutions follow the same rule.
  const nested: Mode = { begin: /\{/, end: /\}/, skip: true };
  const substitution: Mode = { ...nested, begin: /\$\{/ };
  const expressionTokens: Mode[] = [
    { match: /'(?:\\.|[^'\\\n])*'|"(?:\\.|[^"\\\n])*"/, skip: true },
    { ...hljs.C_LINE_COMMENT_MODE, skip: true },
    { ...hljs.C_BLOCK_COMMENT_MODE, skip: true },
    {
      begin: /`/,
      end: /`/,
      skip: true,
      contains: [{ ...hljs.BACKSLASH_ESCAPE, skip: true }, substitution]
    },
    nested
  ];
  nested.contains = expressionTokens;
  substitution.contains = expressionTokens;

  return {
    name: 'Svelte',
    subLanguage: 'xml',
    contains: [
      hljs.COMMENT('<!--', '-->'),
      {
        begin: /<script(?=[\s>])(?:"[^"]*"|'[^']*'|[^>"'])*>/,
        end: /<\/script\s*>/,
        excludeBegin: true,
        excludeEnd: true,
        subLanguage: 'svelte-script'
      },
      {
        begin: /<style(?=[\s>])(?:"[^"]*"|'[^']*'|[^>"'])*>/,
        end: /<\/style\s*>/,
        excludeBegin: true,
        excludeEnd: true,
        subLanguage: 'css'
      },
      {
        begin: /\{/,
        end: /\}/,
        subLanguage: 'svelte-script',
        contains: [{ scope: 'keyword', match: /(?<=\{)[#:/@][a-z]+\b/ }, ...expressionTokens]
      }
    ]
  };
};

export default svelte;
