import typescript from 'highlight.js/lib/languages/typescript';
import type { LanguageFn } from 'highlight.js';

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
  return {
    name: 'Svelte',
    aliases: ['.svelte'],
    subLanguage: 'xml',
    contains: [
      hljs.COMMENT('<!--', '-->'),
      {
        begin: /<script(?=[\s>])[^>]*>/,
        end: /<\/script\s*>/,
        excludeBegin: true,
        excludeEnd: true,
        subLanguage: 'svelte-script'
      },
      {
        begin: /<style(?=[\s>])[^>]*>/,
        end: /<\/style\s*>/,
        excludeBegin: true,
        excludeEnd: true,
        subLanguage: 'css'
      },
      {
        begin: /\{/,
        end: /\}/,
        subLanguage: 'svelte-script',
        contains: [
          { scope: 'keyword', match: /(?<=\{)[#:/@][a-z]+\b/ },
          { begin: /\{/, end: /\}/, skip: true, contains: ['self'] },
          { ...hljs.QUOTE_STRING_MODE, skip: true },
          { ...hljs.APOS_STRING_MODE, skip: true },
          { ...hljs.C_BLOCK_COMMENT_MODE, skip: true }
        ]
      }
    ]
  };
};

export default svelte;
