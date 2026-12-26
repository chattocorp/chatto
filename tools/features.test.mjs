import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { discoveryEntries, projections, validate } from './features.mjs';

test('feature metadata matches features.json', () => {
  for (const [path, expected] of projections()) {
    assert.equal(
      readFileSync(path, 'utf8'),
      expected,
      path + ' is stale. Run mise codegen-features.'
    );
  }
});

test('reject ambiguous feature IDs, unknown maturity and unpublished discovery targets', () => {
  const feature = {
    id: 'search',
    fdr: 'FDR-033',
    name: 'Search',
    category: 'Messaging',
    maturity: 'experimental'
  };
  const discovery = [{ id: 'search', feature: 'search', introducedVersion: '1.0.0' }];
  assert.throws(() => validate({ features: [feature, feature], discovery }), /Duplicate ID/);
  for (const maturity of ['unknown', 'planned', 'proposed', 'retired']) {
    assert.throws(() => validate({ features: [{ ...feature, maturity }], discovery }));
  }
});

test('every published product has exactly one canonical row alongside existing discovery IDs', () => {
  const catalog = JSON.parse(readFileSync('features.json', 'utf8'));
  const entries = discoveryEntries(catalog);
  const categories = JSON.parse(
    projections(catalog).get('apps/frontend/src/lib/featureCategories.json')
  );
  const ids = new Set(entries.map((entry) => entry.id));
  assert.equal(ids.size, entries.length);
  assert.deepEqual(
    entries
      .slice(0, catalog.discovery.length)
      .map(({ id, feature, introducedVersion }) => ({ id, feature, introducedVersion })),
    catalog.discovery
  );
  for (const product of catalog.features) {
    const published = ['stable', 'beta', 'experimental', 'deprecated'].includes(product.maturity);
    const row = entries.find((entry) => entry.id === product.id);
    assert.equal(Boolean(row), published, product.id);
    assert.equal(categories[product.id], published ? product.category : undefined);
    if (published) {
      assert.equal(row.feature, product.id);
      assert.equal(row.maturity, product.maturity);
    }
  }
  assert.ok(entries.every((entry) => ids.has(entry.feature)));
});

test('accept a product version and reject a collision with another product', () => {
  const catalog = JSON.parse(readFileSync('features.json', 'utf8'));
  const quickSwitcher = catalog.features.find((entry) => entry.id === 'quickSwitcher');
  quickSwitcher.introducedVersion = '1.2.3';
  const row = discoveryEntries(catalog).find((entry) => entry.id === 'quickSwitcher');
  assert.equal(row.introducedVersion, '1.2.3');
  assert.equal(row.clientOnly, true);
  catalog.discovery.push({ id: 'quickSwitcher', feature: 'threads', introducedVersion: '1.2.3' });
  assert.throws(() => discoveryEntries(catalog), /collides/);
});

test('a promotion changes both FDR views, the app and server maturity together', () => {
  const catalog = JSON.parse(readFileSync('features.json', 'utf8'));
  const jobs = catalog.features.find(({ id }) => id === 'backgroundJobs');
  for (const [maturity, status] of [
    ['experimental', 'Experimental'],
    ['beta', 'Beta'],
    ['stable', 'Active']
  ]) {
    jobs.maturity = maturity;
    const output = projections(catalog);
    assert.equal(
      output.get('docs/fdr/FDR-056-background-jobs.md').split('\n')[2],
      '**Status:** ' + status
    );
    assert.equal(
      output
        .get('docs/fdr/INDEX.md')
        .split('\n')
        .find((row) => row.startsWith('| [FDR-056]'))
        .split('|')[3]
        .trim(),
      status
    );
    assert.equal(
      JSON.parse(output.get('apps/frontend/src/lib/featureMaturity.json')).backgroundJobs,
      maturity
    );
    const server = 'cli/internal/connectapi/feature_catalog_gen.go';
    const row = output
      .get(server)
      .split('\n')
      .find((line) => line.includes('Id: "backgroundJobs"'));
    assert.ok(row.includes('FeatureMaturity_FEATURE_MATURITY_' + maturity.toUpperCase()), row);
  }
});
