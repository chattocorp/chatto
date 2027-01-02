// For more info, see https://github.com/storybookjs/eslint-plugin-storybook#configuration-flat-config-format
import storybook from 'eslint-plugin-storybook';

import prettier from 'eslint-config-prettier';
import { includeIgnoreFile } from '@eslint/compat';
import js from '@eslint/js';
import svelte from 'eslint-plugin-svelte';
import globals from 'globals';
import { fileURLToPath } from 'node:url';
import ts from 'typescript-eslint';
import svelteConfig from './svelte.config.options.js';
import { reactiveEscapeHatchesConfig } from './eslint/no-reactive-escape-hatches.js';
import reactiveEscapeHatchesBaseline from './eslint/reactive-escape-hatches.json' with { type: 'json' };

const gitignorePath = fileURLToPath(new URL('./.gitignore', import.meta.url));

// Changing extraFileExtensions between files makes TypeScript reload the project.
const projectOptions = { projectService: true, extraFileExtensions: ['.svelte'] };

export default ts.config(
  includeIgnoreFile(gitignorePath),
  js.configs.recommended,
  ...ts.configs.recommended,
  ...svelte.configs.recommended,
  prettier,
  ...svelte.configs.prettier,
  {
    languageOptions: {
      globals: { ...globals.browser, ...globals.node }
    },
    rules: {
      // typescript-eslint strongly recommend that you do not use the no-undef lint rule on TypeScript projects.
      // see: https://typescript-eslint.io/troubleshooting/faqs/eslint/#i-get-errors-from-the-no-undef-rule-about-global-variables-not-being-defined-even-though-there-are-no-typescript-errors
      'no-undef': 'off',
      // Allow unused variables prefixed with underscore (convention for intentionally unused)
      '@typescript-eslint/no-unused-vars': [
        'error',
        {
          argsIgnorePattern: '^_',
          varsIgnorePattern: '^_',
          caughtErrorsIgnorePattern: '^_'
        }
      ]
    }
  },
  {
    files: ['**/*.svelte', '**/*.svelte.ts', '**/*.svelte.js'],
    languageOptions: {
      parserOptions: {
        ...projectOptions,
        parser: ts.parser,
        svelteConfig
      }
    }
  },
  {
    // Navigation helpers return ResolvedPathname; the navigation rule needs
    // TypeScript information to check these paths without resolving them twice.
    files: ['src/lib/navigation/*.ts', 'src/lib/dm/*.ts', 'src/lib/notifications/*.ts'],
    languageOptions: {
      parserOptions: projectOptions
    }
  },
  {
    // Show failed operations through $lib/utils/errorMessage. It localizes
    // access, network, and conflict errors and removes the ConnectError code
    // prefix. An inline `error.message` conversion bypasses both.
    files: ['src/**/*.ts', 'src/**/*.svelte'],
    ignores: ['src/**/*.spec.ts', 'src/**/*.test.ts', 'src/lib/utils/errorMessage.ts'],
    rules: {
      'no-restricted-syntax': [
        'error',
        {
          selector:
            "ConditionalExpression[test.operator='instanceof'][test.right.name='Error'][consequent.property.name='message']",
          message: 'Use errorMessage() or toastError() from $lib/utils/errorMessage.'
        }
      ]
    }
  },
  // New $effect and untrack calls need a `// reactive-escape-hatch: <reason>`
  // comment. scripts/reactive-escape-hatches.mjs keeps the baseline current.
  reactiveEscapeHatchesConfig(reactiveEscapeHatchesBaseline),
  {
    // Queries and mutations use the shared client that $lib/query/client binds.
    files: ['src/**/*.ts', 'src/**/*.svelte'],
    ignores: ['src/lib/query/client.ts'],
    rules: {
      'no-restricted-imports': [
        'error',
        {
          paths: [
            {
              name: '@tanstack/svelte-query',
              importNames: ['createQuery', 'createInfiniteQuery', 'createMutation'],
              message:
                'Import createQuery, createInfiniteQuery, and createMutation from $lib/query/client.'
            }
          ]
        }
      ]
    }
  },
  {
    // Playwright parses the first parameter's source text to determine which
    // fixtures a test needs, and rejects an Identifier (e.g. `_`) at runtime
    // with "First argument must use the object destructuring pattern".
    // The empty `{}` pattern is the *only* way to declare a hook that takes
    // `testInfo` without requesting any fixtures, so `no-empty-pattern` is
    // disabled exclusively for the e2e directory.
    //
    // E2E tests also commonly destructure setup-return values for side effects
    // or route parity while only using part of the result. Keep unused-var
    // enforcement on for app code, but don't make historical e2e fixture shape
    // churn block the lint gate.
    files: ['e2e/**/*.ts'],
    rules: {
      'no-empty-pattern': 'off',
      '@typescript-eslint/no-unused-vars': 'off'
    }
  },
  storybook.configs['flat/recommended']
);
