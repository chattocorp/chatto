import { describe, it, expect } from 'vitest';
import { matchRoom, searchField, roomQuery } from './roomSearch';

function match(query: string, name: string, group = '', description = '') {
  const q = roomQuery(query);
  return q && matchRoom(q, searchField(name), searchField(group), searchField(description));
}
describe('room discovery', () => {
  it.each([
    ['cafe|CAFÉ|Cafe\u0301', 'Café crew', 2],
    ['zurich|ZÜRICH', 'Zürich office', 2],
    ['strasse|Straße', 'Straße', 1],
    ['istanbul|İstanbul', 'İstanbul', 1],
    ['krakow', 'Kraków', 1],
    ['malmo', 'Malmö', 1],
    ['sao paulo', 'São Paulo', 1],
    ['design crit|design-crit', 'design-critique', 2],
    ['critique design', 'design-critique', 3],
    ['#backend|  Backend ', 'backend', 1],
    ['ελληνικα|ΕΛΛΗΝΙΚΆ', 'Ελληνικά', 1],
    ['русск', 'русский', 2],
    ['日本', '日本語-開発', 2],
    ['開発', '日本語-開発', 3],
    ['日本', '日本語チャット', 2],
    ['العربية', 'العَرَبِيَّة', 1],
    ['עברית', 'עברית', 1],
    ['हिन्दी', 'हिन्दी', 1],
    ['ไทย', 'ไทย', 1],
    ['🎉', '🎉 party', 2],
    ['party', '🎉 party', 3],
    ['party', 'lan-party', 3],
    ['design_system', 'Ｄｅｓｉｇｎ—system', 1]
  ] as const)('ranks %s against %s', (queries, name, rank) => {
    for (const query of queries.split('|')) expect(match(query, name)?.rank).toBe(rank);
  });
  it.each([
    [
      'project alpha|project-alpha',
      ['project-alpha', 'project-alpha-2', 'project-alpha-migration'],
      [1, 2, 2]
    ],
    [
      'design',
      ['design', 'design-critique', 'design-system', 'accessibility-design', 'api-design', 'icons'],
      [1, 2, 2, 3, 3, 5]
    ],
    ['uber', ['Über uns', 'kubernetes', 'sdk'], [2, 4, 6]],
    ['new', ['new-joiners', 'newsletter', 'company-news', 'renewals'], [2, 2, 3, 4]],
    ['Engineering', ['engineering', 'accessibility', 'api-design', 'architecture'], [1, 5, 5, 5]]
  ] as const)('orders %s', (queries, names, ranks) => {
    for (const query of queries.split('|')) {
      const results = [...names]
        .reverse()
        .map((name) => ({
          name,
          rank: match(
            query,
            name,
            name === 'icons' ? 'Design' : 'Engineering',
            name === 'sdk' ? 'Kubernetes' : ''
          )?.rank
        }))
        .sort((a, b) => a.rank! - b.rank! || a.name.localeCompare(b.name, 'en'));
      expect(results.map((x) => x.name)).toEqual(names);
      expect(results.map((x) => x.rank)).toEqual(ranks);
    }
  });
  it('combines fields and maps highlights to whole graphemes', () => {
    expect(match('eng back', 'backend', 'Engineering')?.rank).toBe(5);
    const recipe = match(
      'creme brulee',
      'recipes',
      'Food',
      'Share what you cook. Vegetarian and vegan welcome. Crème brûlée experts wanted.'
    );
    expect(recipe?.rank).toBe(6);
    expect(recipe?.excerpt).toBe('…Crème brûlée experts wanted.');
    expect(match('strasse', 'Straße')?.name).toEqual([{ start: 0, end: 6 }]);
    expect(match('cafe', 'Cafe\u0301')?.name).toEqual([{ start: 0, end: 5 }]);
    expect(match('हि', 'हिन्दी')?.name).toEqual([{ start: 0, end: 2 }]);
  });
  it('rejects typos, synonyms, transliterations and joined words', () => {
    for (const q of [
      'bakend',
      'backedn',
      'desing',
      'designcritique',
      'nihongo',
      'zuerich',
      'server',
      'हिनदी'
    ])
      expect(match(q, 'backend design-critique 日本語 Zürich हिन्दी')).toBeNull();
    for (const q of ['#', '-', '…', ' ']) expect(roomQuery(q)).toBeNull();
  });
});

it('brings the term found only in the description into the excerpt', () => {
  const result = match(
    'recipes creme',
    'recipes',
    'Food',
    'see our recipes page for lots of things and also Crème brûlée'
  );
  expect(result?.excerpt).toBe('…Crème brûlée');
  expect(result?.description).toEqual([{ start: 1, end: 6 }]);
});
