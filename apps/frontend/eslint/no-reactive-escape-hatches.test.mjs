import { describe, it } from 'node:test';
import { resolve } from 'node:path';
import { RuleTester } from 'eslint';
import svelte from 'eslint-plugin-svelte';
import ts from 'typescript-eslint';
import { frontendRoot, rule } from './no-reactive-escape-hatches.js';

RuleTester.describe = describe;
RuleTester.it = it;

const svelteParser = svelte.configs.base.find((config) => config.files?.includes('**/*.svelte.ts'))
  .languageOptions.parser;

const tester = new RuleTester({
  languageOptions: { parser: svelteParser, parserOptions: { parser: ts.parser } }
});

const moduleFile = resolve(frontendRoot, 'src/lib/example.svelte.ts');
const componentFile = resolve(frontendRoot, 'src/lib/Example.svelte');
const baseline = (counts) => [{ baseline: { 'src/lib/example.svelte.ts': counts } }];

tester.run('no-reactive-escape-hatches', rule, {
  valid: [
    {
      name: 'baseline uses pass',
      filename: moduleFile,
      options: baseline({ effect: 2, untrack: 1 }),
      code: `import { untrack } from 'svelte';
$effect(() => {});
$effect.pre(() => untrack(() => 1));`
    },
    {
      name: 'marked uses do not count',
      filename: moduleFile,
      code: `import { untrack } from 'svelte';
// reactive-escape-hatch: sync with the external player
$effect(() => {});
// reactive-escape-hatch: snapshot of the first value
const first = untrack(() => 1);`
    },
    {
      name: 'a local untrack that is not from svelte is not flagged',
      filename: moduleFile,
      code: `function untrack(fn) { return fn(); }
untrack(() => 1);`
    },
    {
      name: 'a parameter that shadows the svelte untrack is not flagged',
      filename: moduleFile,
      code: `import { untrack } from 'svelte';
function run(untrack) { return untrack(() => 1); }`
    },
    {
      name: '$effect.tracking is not flagged',
      filename: moduleFile,
      code: `const tracking = $effect.tracking();`
    },
    {
      name: 'marked use in a Svelte component passes',
      filename: componentFile,
      code: `<script lang="ts">
  // reactive-escape-hatch: sync with the external player
  $effect(() => {});
</script>`
    }
  ],
  invalid: [
    {
      name: 'a new $effect fails',
      filename: moduleFile,
      code: `$effect(() => {});`,
      errors: [{ messageId: 'effect' }]
    },
    {
      name: 'a new $effect in a Svelte component fails',
      filename: componentFile,
      code: `<script lang="ts">
  let count = $state(0);
  $effect(() => console.log(count));
</script>`,
      errors: [{ messageId: 'effect' }]
    },
    {
      name: '$effect.pre and $effect.root count as effects',
      filename: moduleFile,
      options: baseline({ effect: 1 }),
      code: `$effect.pre(() => {});
$effect.root(() => {});`,
      errors: [{ messageId: 'effect', line: 2, data: { name: '$effect.root' } }]
    },
    {
      name: 'uses above the baseline fail, renamed untrack included',
      filename: moduleFile,
      options: baseline({ effect: 1, untrack: 1 }),
      code: `import { untrack as peek } from 'svelte';
$effect(() => {});
$effect(() => {});
peek(() => 1);
peek(() => 2);`,
      errors: [
        { messageId: 'effect', line: 3 },
        { messageId: 'untrack', line: 5 }
      ]
    },
    {
      name: 'a namespace untrack and a call before the import fail',
      filename: moduleFile,
      code: `untrack(() => 1);
import { untrack } from 'svelte';
import * as Svelte from 'svelte';
Svelte.untrack(() => 2);`,
      errors: [
        { messageId: 'untrack', line: 1 },
        { messageId: 'untrack', line: 4 }
      ]
    },
    {
      name: 'an empty reason fails and the use counts',
      filename: moduleFile,
      code: `// reactive-escape-hatch:
$effect(() => {});`,
      errors: [{ messageId: 'emptyReason' }, { messageId: 'effect' }]
    },
    {
      name: 'a comment that is not directly before the call does not mark it',
      filename: moduleFile,
      code: `// reactive-escape-hatch: sync with the external player
const a = 1;
$effect(() => {});`,
      errors: [{ messageId: 'effect' }]
    }
  ]
});
