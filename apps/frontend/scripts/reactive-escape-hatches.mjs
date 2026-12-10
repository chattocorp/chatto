// Keeps eslint/reactive-escape-hatches.json equal to the real counts of
// unmarked $effect and untrack uses, so the baseline can only go down.
//
//   node scripts/reactive-escape-hatches.mjs           # fail when the baseline is wrong
//   node scripts/reactive-escape-hatches.mjs --update  # write the real counts
//
// The script runs only the chatto/no-reactive-escape-hatches rule with an
// empty baseline. Each report is then one unmarked use. It ignores inline
// `eslint-disable` comments, so a disabled use still counts and fails the check.
import { readFile, writeFile } from 'node:fs/promises';
import { resolve } from 'node:path';
import { ESLint } from 'eslint';
import svelte from 'eslint-plugin-svelte';
import ts from 'typescript-eslint';
import { frontendRoot, reactiveEscapeHatchesConfig } from '../eslint/no-reactive-escape-hatches.js';

const baselinePath = resolve(frontendRoot, 'eslint/reactive-escape-hatches.json');
const update = process.argv.includes('--update');

const eslint = new ESLint({
  cwd: frontendRoot,
  allowInlineConfig: false,
  overrideConfigFile: true,
  overrideConfig: [
    ts.configs.base,
    ...svelte.configs.base,
    {
      files: ['**/*.svelte', '**/*.svelte.ts'],
      languageOptions: { parserOptions: { parser: ts.parser } }
    },
    reactiveEscapeHatchesConfig({})
  ]
});

/** @type {Record<string, { effect?: number, untrack?: number }>} */
const actual = {};
for (const result of await eslint.lintFiles(['src'])) {
  for (const message of result.messages) {
    if (message.fatal) throw new Error(`${result.filePath}: ${message.message}`);
    if (message.messageId !== 'effect' && message.messageId !== 'untrack') continue;
    const file = result.filePath
      .slice(frontendRoot.length + 1)
      .split('\\')
      .join('/');
    const counts = (actual[file] ??= {});
    counts[message.messageId] = (counts[message.messageId] ?? 0) + 1;
  }
}

const sorted = Object.fromEntries(
  Object.keys(actual)
    .sort()
    .map((file) => [file, { effect: actual[file].effect ?? 0, untrack: actual[file].untrack ?? 0 }])
);

if (update) {
  await writeFile(baselinePath, `${JSON.stringify(sorted, null, 2)}\n`);
  console.log(`Wrote ${Object.keys(sorted).length} files to eslint/reactive-escape-hatches.json.`);
  process.exit(0);
}

const baseline = JSON.parse(await readFile(baselinePath, 'utf8'));
const problems = [];
for (const file of new Set([...Object.keys(baseline), ...Object.keys(sorted)])) {
  for (const kind of ['effect', 'untrack']) {
    const expected = baseline[file]?.[kind] ?? 0;
    const real = sorted[file]?.[kind] ?? 0;
    if (expected !== real) problems.push(`${file}: ${kind} baseline ${expected}, real ${real}`);
  }
}

if (problems.length > 0) {
  console.error('The reactive escape hatch baseline does not match the code:');
  for (const problem of problems) console.error(`  ${problem}`);
  console.error(
    'When you removed uses, run `pnpm lint:ratchet --update` and commit the baseline. ' +
      'Do not add new uses to the baseline: mark a necessary use with `// reactive-escape-hatch: <reason>`.'
  );
  process.exit(1);
}
console.log('The reactive escape hatch baseline matches the code.');
