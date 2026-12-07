// @ts-check
import { dirname, relative, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

/**
 * The `chatto/no-reactive-escape-hatches` rule stops new `$effect` and `untrack`
 * calls in the frontend. See the "Svelte 5 Rules" in `apps/frontend/AGENTS.md`
 * and rules 1–6 of the `chatto-frontend-review` skill.
 *
 * - `$effect(...)`, `$effect.pre(...)`, and `$effect.root(...)` count as
 *   `effect` uses. A call of `untrack` that is imported from `svelte` counts as
 *   an `untrack` use.
 * - The `baseline` option maps a file path (relative to `apps/frontend`) to the
 *   counts `{ effect, untrack }` that the file can have. The rule reports each
 *   use above the count, in source order. A file without an entry has the
 *   count 0.
 * - A use with the comment `// reactive-escape-hatch: <reason>` directly before
 *   it does not count. When the call does not start its statement, the comment
 *   can be directly before the statement. The reason must not be empty.
 *
 * `scripts/reactive-escape-hatches.mjs` keeps the baseline equal to the real
 * counts.
 */

/** @typedef {{ effect?: number, untrack?: number }} Counts */
/** @typedef {Record<string, Counts>} Baseline */

/** The directory that contains `src/`. Baseline paths are relative to it. */
export const frontendRoot = resolve(dirname(fileURLToPath(import.meta.url)), '..');

/** The files where the rule applies. `*.ts` includes `*.svelte.ts`. */
export const files = ['src/**/*.svelte', 'src/**/*.ts'];

/** Specs and tests can use the escape hatches. `*.spec.ts` includes `*.svelte.spec.ts`. */
export const ignores = ['src/**/*.spec.ts', 'src/**/*.test.ts'];

const MARKER = 'reactive-escape-hatch:';
const EFFECT_METHODS = new Set(['pre', 'root']);

/** @type {import('eslint').Rule.RuleModule} */
export const rule = {
  meta: {
    type: 'problem',
    docs: {
      description:
        'Disallow new $effect and untrack calls above the baseline, unless a reactive-escape-hatch comment explains them.'
    },
    schema: [
      {
        type: 'object',
        properties: { baseline: { type: 'object' } },
        additionalProperties: false
      }
    ],
    messages: {
      effect:
        'New {{name}} call. Use an event handler or $derived (see apps/frontend/AGENTS.md). If an effect is necessary, add `// reactive-escape-hatch: <reason>` directly before it.',
      untrack:
        'New untrack call. Fix the data flow instead (see apps/frontend/AGENTS.md). If untrack is necessary, add `// reactive-escape-hatch: <reason>` directly before it.',
      emptyReason: 'Give a reason after `reactive-escape-hatch:`.'
    }
  },

  create(context) {
    /** @type {Baseline} */
    const baseline = context.options[0]?.baseline ?? {};
    const file = relative(frontendRoot, context.filename).split('\\').join('/');
    const allowed = baseline[file] ?? {};
    const { sourceCode } = context;

    /** Local names of `untrack` imported from `svelte`. */
    const untrackNames = new Set();
    /** @type {{ effect: { node: import('estree').Node, name: string }[], untrack: { node: import('estree').Node, name: string }[] }} */
    const uses = { effect: [], untrack: [] };

    /**
     * Returns the marker comment directly before the call or its statement.
     * @param {import('estree').Node} node
     */
    function markerFor(node) {
      let comments = sourceCode.getCommentsBefore(node);
      if (comments.length === 0) {
        const statement = sourceCode
          .getAncestors(node)
          .findLast((ancestor) => /(Statement|Declaration)$/.test(ancestor.type));
        if (statement) comments = sourceCode.getCommentsBefore(statement);
      }
      const last = comments.at(-1);
      if (!last || last.type !== 'Line') return null;
      const text = last.value.trim();
      return text.startsWith(MARKER)
        ? { comment: last, reason: text.slice(MARKER.length).trim() }
        : null;
    }

    return {
      ImportDeclaration(node) {
        if (node.source.value !== 'svelte') return;
        for (const specifier of node.specifiers) {
          if (
            specifier.type === 'ImportSpecifier' &&
            specifier.imported.type === 'Identifier' &&
            specifier.imported.name === 'untrack'
          ) {
            untrackNames.add(specifier.local.name);
          }
        }
      },

      CallExpression(node) {
        const { callee } = node;
        /** @type {'effect' | 'untrack' | null} */
        let kind = null;
        let name = '';
        if (callee.type === 'Identifier' && callee.name === '$effect') {
          kind = 'effect';
          name = '$effect';
        } else if (
          callee.type === 'MemberExpression' &&
          callee.object.type === 'Identifier' &&
          callee.object.name === '$effect' &&
          callee.property.type === 'Identifier' &&
          EFFECT_METHODS.has(callee.property.name)
        ) {
          kind = 'effect';
          name = `$effect.${callee.property.name}`;
        } else if (callee.type === 'Identifier' && untrackNames.has(callee.name)) {
          // Imports come before use in valid modules, so the name is known here.
          kind = 'untrack';
          name = 'untrack';
        }
        if (!kind) return;

        const marker = markerFor(node);
        if (marker && marker.reason) return;
        if (marker) context.report({ loc: marker.comment.loc, messageId: 'emptyReason' });
        uses[kind].push({ node, name });
      },

      'Program:exit'() {
        for (const kind of /** @type {const} */ (['effect', 'untrack'])) {
          for (const use of uses[kind].slice(allowed[kind] ?? 0)) {
            context.report({ node: use.node, messageId: kind, data: { name: use.name } });
          }
        }
      }
    };
  }
};

/**
 * Returns the flat-config block that enables the rule for the frontend
 * sources with the given baseline.
 * @param {Baseline} baseline
 * @returns {import('eslint').Linter.Config}
 */
export function reactiveEscapeHatchesConfig(baseline) {
  return {
    files,
    ignores,
    plugins: { chatto: { rules: { 'no-reactive-escape-hatches': rule } } },
    rules: { 'chatto/no-reactive-escape-hatches': ['error', { baseline }] }
  };
}
