import { normalizeCodeLanguage } from './codeLanguage';
import { highlightTreeSpans } from './highlightTreeSpans';
import { createLowlight } from 'lowlight';
import {
  aliasesByLanguage,
  languageAliases as bundledLanguageAliases
} from 'virtual:chatto-highlight-language-metadata';
import type { LanguageFn } from 'highlight.js';

type HighlightLanguageModule = {
  default: LanguageFn;
};

const languageModules = import.meta.glob<HighlightLanguageModule>([
  '/node_modules/highlight.js/es/languages/*.js',
  '!/node_modules/highlight.js/es/languages/*.js.js'
]);

const languageImporters = new Map<string, () => Promise<HighlightLanguageModule>>();

for (const [path, importer] of Object.entries(languageModules)) {
  const language = path.match(/\/([^/]+)\.js$/)?.[1];
  if (language) languageImporters.set(language, importer);
}

// Highlight.js does not ship Mermaid. Keep the local grammar lazy and out of
// the automatic language-detection set: rendering remains an explicit choice.
languageImporters.set('mermaid', () => import('./mermaid/highlight'));

// Lean and Odin ship separately from Highlight.js. Use the same lazy loading
// path for message fences and both composers, without changing automatic
// detection.
languageImporters.set('lean', () => import('highlightjs-lean'));
languageImporters.set('odin', () => import('highlightjs-odinlang'));

// No Bend or Isabelle grammar exists for Highlight.js. Load the local ones the
// same way.
languageImporters.set('bend', () => import('./bendHighlight'));
languageImporters.set('isabelle', () => import('./isabelleHighlight'));

// Load embedded grammars even when Svelte is the first fence on the page.
languageImporters.set('svelte', async () => {
  const [grammar] = await Promise.all([
    import('highlight.svelte'),
    ensureCodeLanguagesLoaded(['xml', 'javascript', 'typescript', 'css'])
  ]);
  return grammar;
});

// The generated aliases cover only the languages that Highlight.js bundles.
const languageAliases: Record<string, string> = {
  ...bundledLanguageAliases,
  isar: 'isabelle',
  thy: 'isabelle',
  '.svelte': 'svelte'
};

const languageLoadPromises = new Map<string, Promise<boolean>>();

const preferredCodeLanguageOptions = [
  { value: 'text', label: 'TEXT' },
  { value: 'ts', label: 'TS' },
  { value: 'js', label: 'JS' },
  { value: 'json', label: 'JSON' },
  { value: 'html', label: 'HTML' },
  { value: 'css', label: 'CSS' },
  { value: 'bash', label: 'BASH' },
  { value: 'py', label: 'PY' },
  { value: 'go', label: 'GO' },
  { value: 'rust', label: 'RUST' },
  { value: 'sql', label: 'SQL' },
  { value: 'yaml', label: 'YAML' },
  { value: 'md', label: 'MD' },
  { value: 'graphql', label: 'GRAPHQL' },
  { value: 'dockerfile', label: 'DOCKERFILE' },
  { value: 'ruby', label: 'RUBY' }
];

const preferredCodeLanguageValues = new Set(
  preferredCodeLanguageOptions.map((language) => language.value)
);

export const CODE_LANGUAGE_OPTIONS = [
  ...preferredCodeLanguageOptions,
  { value: 'svg', label: 'SVG' },
  { value: 'ansi', label: 'ANSI' },
  ...[...languageImporters.keys()]
    .filter((language) => !preferredCodeLanguageValues.has(language))
    .sort()
    .map((language) => ({
      value: language,
      label: language.toUpperCase()
    }))
];

export const lowlight = createLowlight();

/** Resolve the fixed detection set once; grammar modules still load on demand. */
const detectionLanguages = preferredCodeLanguageOptions
  .filter(({ value }) => value !== 'text')
  .map(({ value }) => resolveCodeLanguage(value))
  .filter((language): language is string => language !== null);

/** Guess from a fixed, lazily loaded set, independent of earlier editor use. */
export async function detectCodeLanguage(code: string): Promise<string | null> {
  if (!code.trim()) return null;
  // Highlight.js groups SVG with XML. Only a root SVG gets preview controls.
  if (/^\s*(?:<\?xml[^?]*\?>\s*)?<svg(?=[\s/>])/.test(code)) {
    await ensureCodeLanguageLoaded('svg');
    return 'svg';
  }
  await ensureCodeLanguagesLoaded(detectionLanguages);
  // A partial set could produce a different guess. Leave the block plain on failure.
  if (!detectionLanguages.every((language) => lowlight.registered(language))) return null;
  const result = lowlight.highlightAuto(code, { subset: detectionLanguages });
  // One common keyword also matches ordinary prose and terminal output.
  return (result.data?.relevance ?? 0) >= 2 ? (result.data?.language ?? null) : null;
}

/** Return editor spans for a loaded grammar, or null if highlighting is unavailable. */
export function highlightCodeSpans(language: string | null, code: string) {
  const resolved = resolveCodeLanguage(language);
  if (!resolved || !lowlight.registered(resolved)) return null;
  return highlightTreeSpans(lowlight.highlight(resolved, code).children);
}

export function resolveCodeLanguage(language: string | null | undefined): string | null {
  const normalized = normalizeCodeLanguage(language);
  if (languageImporters.has(normalized)) return normalized;
  return languageAliases[normalized] ?? null;
}

export function isCodeLanguageLoaded(language: string | null | undefined): boolean {
  const normalized = normalizeCodeLanguage(language);
  const resolved = resolveCodeLanguage(normalized);
  return Boolean(resolved && (lowlight.registered(normalized) || lowlight.registered(resolved)));
}

export async function ensureCodeLanguageLoaded(
  language: string | null | undefined
): Promise<boolean> {
  const resolved = resolveCodeLanguage(language);
  if (!resolved) return false;
  if (lowlight.registered(resolveCodeLanguage(language) ?? resolved)) return false;

  const existing = languageLoadPromises.get(resolved);
  if (existing) return existing;

  const loadPromise = (async () => {
    const importer = languageImporters.get(resolved);
    if (!importer) return false;

    try {
      const module = await importer();
      lowlight.register(resolved, module.default);
      const aliases = aliasesByLanguage[resolved];
      if (aliases) lowlight.registerAlias(resolved, aliases);
      return true;
    } catch (err) {
      languageLoadPromises.delete(resolved);
      console.warn('[CodeHighlighting] Failed to load language:', resolved, err);
      return false;
    }
  })();

  languageLoadPromises.set(resolved, loadPromise);
  return loadPromise;
}

export async function ensureCodeLanguagesLoaded(
  languages: Iterable<string | null | undefined>
): Promise<boolean> {
  const results = await Promise.all(
    [...languages].map((language) => ensureCodeLanguageLoaded(language))
  );
  return results.some(Boolean);
}
