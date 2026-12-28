import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { describe, expect, it } from 'vitest';
import { identicalTranslations } from './identicalTranslations';
import { baseLocale, fallbackLocales, selectableLocales } from './locales';

const messagesRoot = fileURLToPath(new URL('../../../messages/', import.meta.url));
const sourceRoot = fileURLToPath(new URL('../../../src/', import.meta.url));
const sparseLocales = new Set(Object.keys(fallbackLocales));
const pluralCategories = new Set(['zero', 'one', 'two', 'few', 'many', 'other']);

function placeholders(value: string): string[] {
  return [...value.matchAll(/\{[^{}]+\}/g)].map(([match]) => match).sort();
}

function isPlural(value: unknown): value is Record<string, string> {
  if (typeof value !== 'object' || value === null || Array.isArray(value)) return false;
  return (
    Object.keys(value).length > 0 &&
    Object.entries(value).every(
      ([key, branch]) => pluralCategories.has(key) && typeof branch === 'string'
    )
  );
}

function compareCatalogValue(source: unknown, translated: unknown, path: string): void {
  if (isPlural(source)) {
    expect(isPlural(translated), `${path} must remain a plural object`).toBe(true);
    expect((translated as Record<string, string>).other, `${path} must define other`).toBeTypeOf(
      'string'
    );
    const expectedPlaceholders = placeholders(source.other);
    for (const [category, branch] of Object.entries(translated as Record<string, string>)) {
      expect(placeholders(branch), `${path}.${category} must preserve placeholders`).toEqual(
        expectedPlaceholders
      );
    }
    return;
  }

  if (source && typeof source === 'object') {
    expect(translated, `${path} must remain an object`).toBeTypeOf('object');
    expect(Array.isArray(translated), `${path} must not become an array`).toBe(false);
    expect(Object.keys(translated as object), `${path} must keep the same keys`).toEqual(
      Object.keys(source)
    );
    for (const [key, value] of Object.entries(source)) {
      compareCatalogValue(value, (translated as Record<string, unknown>)[key], `${path}.${key}`);
    }
    return;
  }

  expect(typeof translated, `${path} must keep its scalar type`).toBe(typeof source);
  if (typeof source !== 'string' || typeof translated !== 'string') return;

  expect(placeholders(translated), `${path} must preserve placeholders`).toEqual(
    placeholders(source)
  );
  if (source.includes('Chatto')) {
    expect(translated, `${path} must preserve the Chatto product name`).toContain('Chatto');
  }
}

function compareCatalogOverlay(source: unknown, overlay: unknown, path: string): void {
  if (isPlural(source)) {
    expect(isPlural(overlay), `${path} must remain a plural object`).toBe(true);
    expect((overlay as Record<string, string>).other, `${path} must define other`).toBeTypeOf(
      'string'
    );
    const expectedPlaceholders = placeholders(source.other);
    for (const [category, branch] of Object.entries(overlay as Record<string, string>)) {
      expect(placeholders(branch), `${path}.${category} must preserve placeholders`).toEqual(
        expectedPlaceholders
      );
    }
    return;
  }

  if (source && typeof source === 'object') {
    expect(overlay, `${path} must remain an object`).toBeTypeOf('object');
    expect(Array.isArray(overlay), `${path} must not be an array`).toBe(false);
    for (const [key, value] of Object.entries(overlay as Record<string, unknown>)) {
      expect(
        key in (source as Record<string, unknown>),
        `${path}.${key} must exist in the fallback`
      ).toBe(true);
      compareCatalogOverlay((source as Record<string, unknown>)[key], value, `${path}.${key}`);
    }
    return;
  }

  expect(typeof overlay, `${path} must keep its scalar type`).toBe(typeof source);
  if (typeof source === 'string' && typeof overlay === 'string') {
    expect(placeholders(overlay), `${path} must preserve placeholders`).toEqual(
      placeholders(source)
    );
  }
}

function sourceFiles(root: string): string[] {
  return readdirSync(root, { withFileTypes: true }).flatMap((entry) => {
    const path = join(root, entry.name);
    if (entry.isDirectory()) return sourceFiles(path);
    return /\.(?:svelte|ts)$/.test(entry.name) ? [path] : [];
  });
}

function collectMessageKeys(value: unknown, path = '', keys = new Set<string>()): Set<string> {
  if (typeof value === 'string' || isPlural(value)) {
    keys.add(path);
    return keys;
  }
  if (!value || typeof value !== 'object' || Array.isArray(value)) return keys;
  for (const [key, child] of Object.entries(value)) {
    collectMessageKeys(child, path ? `${path}.${key}` : key, keys);
  }
  return keys;
}

/** Flattens a catalog to message keys; plural objects contribute their `other` branch. */
function flattenMessages(value: unknown, path = '', out = new Map<string, string>()) {
  if (typeof value === 'string') {
    out.set(path, value);
  } else if (isPlural(value)) {
    out.set(path, value.other);
  } else if (value && typeof value === 'object' && !Array.isArray(value)) {
    for (const [key, child] of Object.entries(value)) {
      flattenMessages(child, path ? `${path}.${key}` : key, out);
    }
  }
  return out;
}

/** Counts whitespace-separated words with at least two letters, ignoring placeholders. */
function wordCount(value: string): number {
  return value
    .replace(/\{[^{}]+\}/g, ' ')
    .split(/\s+/)
    .filter((token) => (token.match(/\p{L}/gu) ?? []).length >= 2).length;
}

function expectNoEmptyMessages(value: unknown, path: string): void {
  if (typeof value === 'string') {
    expect(value.trim(), `${path} must not be empty`).not.toBe('');
    return;
  }
  if (!value || typeof value !== 'object' || Array.isArray(value)) return;
  for (const [key, child] of Object.entries(value)) {
    expectNoEmptyMessages(child, `${path}.${key}`);
  }
}

describe('translated message catalogs', () => {
  it('defines every literal message key used by frontend source', () => {
    const sourceKeys = new Set<string>();
    for (const filename of readdirSync(join(messagesRoot, baseLocale)).filter((name) =>
      name.endsWith('.json')
    )) {
      collectMessageKeys(
        JSON.parse(readFileSync(join(messagesRoot, baseLocale, filename), 'utf8')),
        '',
        sourceKeys
      );
    }

    for (const filename of sourceFiles(sourceRoot)) {
      const source = readFileSync(filename, 'utf8');
      for (const match of source.matchAll(/\bm(?:Html)?\(\s*(['"])([^'"\n]+)\1/g)) {
        expect(sourceKeys, `${filename} uses unknown message key ${match[2]}`).toContain(match[2]);
      }
    }
  });

  it('defines every cardinal category for directory, switcher and group layout counts', () => {
    for (const locale of selectableLocales.filter((locale) => !sparseLocales.has(locale))) {
      const catalog = JSON.parse(readFileSync(join(messagesRoot, locale, 'room.json'), 'utf8'));
      const admin = JSON.parse(readFileSync(join(messagesRoot, locale, 'admin.json'), 'utf8'));
      const layout = admin.admin.layout;
      const switcher = JSON.parse(
        readFileSync(join(messagesRoot, locale, 'quick_switcher.json'), 'utf8')
      ).quick_switcher;
      const keys = {
        'quick_switcher.results_count': switcher.results_count,
        'room.directory.results_count': catalog.room.directory.results_count,
        'room.directory.join_all_count': catalog.room.directory.join_all_count,
        'room.directory.join_all_in_group_count': catalog.room.directory.join_all_in_group_count,
        'room.directory.join_all_title_count': catalog.room.directory.join_all_title_count,
        'room.directory.join_all_action_count': catalog.room.directory.join_all_action_count,
        'room.join.member_count': catalog.room.join.member_count,
        'admin.layout.rooms_count': layout.rooms_count,
        'admin.layout.links_count': layout.links_count,
        'admin.layout.archived_count': layout.archived_count
      };
      for (const category of new Intl.PluralRules(locale).resolvedOptions().pluralCategories) {
        for (const [key, forms] of Object.entries(keys))
          expect(forms[category], `${locale}.${key}.${category}`).toBeTypeOf('string');
      }
    }
  });

  it('keeps every complete locale structurally aligned with the source catalog', () => {
    const sourceFiles = readdirSync(join(messagesRoot, baseLocale))
      .filter((filename) => filename.endsWith('.json'))
      .sort();

    for (const locale of selectableLocales.filter((locale) => !sparseLocales.has(locale))) {
      const localeFiles = readdirSync(join(messagesRoot, locale))
        .filter((filename) => filename.endsWith('.json'))
        .sort();
      expect(localeFiles, `${locale} must contain every catalog file`).toEqual(sourceFiles);

      for (const filename of sourceFiles) {
        const source = JSON.parse(readFileSync(join(messagesRoot, baseLocale, filename), 'utf8'));
        const translated = JSON.parse(readFileSync(join(messagesRoot, locale, filename), 'utf8'));
        compareCatalogValue(source, translated, `${locale}.${filename}`);
      }
    }
  });

  it('translates multi-word messages in every complete locale', () => {
    const catalogFiles = readdirSync(join(messagesRoot, baseLocale)).filter((filename) =>
      filename.endsWith('.json')
    );
    const readMessages = (locale: string) => {
      const messages = new Map<string, string>();
      for (const filename of catalogFiles) {
        flattenMessages(
          JSON.parse(readFileSync(join(messagesRoot, locale, filename), 'utf8')),
          '',
          messages
        );
      }
      return messages;
    };
    const source = readMessages(baseLocale);
    const completeLocales = selectableLocales.filter(
      (locale) => locale !== baseLocale && !sparseLocales.has(locale)
    );
    const completeLocaleSet = new Set<string>(completeLocales);
    const untranslated: string[] = [];
    const stale: string[] = [];

    for (const [key, locales] of Object.entries(identicalTranslations)) {
      for (const locale of locales) {
        if (!source.has(key) || !completeLocaleSet.has(locale)) {
          stale.push(`${locale}: ${key}`);
        }
      }
    }

    for (const locale of completeLocales) {
      for (const [key, translated] of readMessages(locale)) {
        const identical = translated === source.get(key) && wordCount(translated) >= 2;
        const allowed = identicalTranslations[key]?.includes(locale) ?? false;
        if (identical && !allowed) untranslated.push(`${locale}: ${key}`);
        if (allowed && !identical) stale.push(`${locale}: ${key}`);
      }
    }

    expect(
      untranslated,
      'translate these messages or list them in identicalTranslations.ts'
    ).toEqual([]);
    expect(stale, 'remove these stale identicalTranslations.ts entries').toEqual([]);
  });

  it('keeps regional catalogs as overlays of their configured fallback', () => {
    for (const [locale, fallback] of Object.entries(fallbackLocales)) {
      const files = readdirSync(join(messagesRoot, locale)).filter((filename) =>
        filename.endsWith('.json')
      );
      for (const filename of files) {
        const source = JSON.parse(readFileSync(join(messagesRoot, fallback, filename), 'utf8'));
        const overlay = JSON.parse(readFileSync(join(messagesRoot, locale, filename), 'utf8'));
        compareCatalogOverlay(source, overlay, `${locale}.${filename}`);
      }
    }
  });

  it('keeps functional account-deletion literals untranslated', () => {
    for (const locale of selectableLocales) {
      const catalog = JSON.parse(
        readFileSync(join(messagesRoot, locale, 'settings.json'), 'utf8')
      ) as {
        settings?: { account?: { delete_modal?: Record<string, string> } };
      };
      const modal = catalog.settings?.account?.delete_modal;
      if (!modal) continue;
      expect(modal.confirm_label, `${locale} must tell users to type DELETE`).toContain('DELETE');
      expect(modal.confirm_placeholder, `${locale} must preserve the DELETE token`).toBe('DELETE');
    }
  });

  it.each(selectableLocales)('keeps every %s message populated', (locale) => {
    for (const filename of readdirSync(join(messagesRoot, locale)).filter((name) =>
      name.endsWith('.json')
    )) {
      expectNoEmptyMessages(
        JSON.parse(readFileSync(join(messagesRoot, locale, filename), 'utf8')),
        `${locale}.${filename}`
      );
    }
  });

  it('keeps syntax-like examples valid', () => {
    for (const locale of selectableLocales.filter((locale) => !sparseLocales.has(locale))) {
      const common = JSON.parse(
        readFileSync(join(messagesRoot, locale, 'common.json'), 'utf8')
      ) as { common: { username_placeholder: string } };
      const preferences = (
        JSON.parse(readFileSync(join(messagesRoot, locale, 'settings.json'), 'utf8')) as {
          settings: {
            preferences: { time_format: Record<'12h' | '24h', { description: string }> };
          };
        }
      ).settings.preferences;

      expect(common.common.username_placeholder, `${locale} must show a valid ASCII username`).toBe(
        'your_username'
      );
      expect(
        preferences.time_format['12h'].description,
        `${locale} must show a 12-hour example`
      ).not.toContain('14:30');
      expect(
        preferences.time_format['12h'].description,
        `${locale} must distinguish 12-hour and 24-hour examples`
      ).not.toBe(preferences.time_format['24h'].description);
    }
  });
});
