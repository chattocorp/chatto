// Runs ESLint on the frontend files that changed since the merge base with the
// base branch: committed, staged, unstaged, and untracked files.
//
// GEORDI_BASE_SHA selects the base. Without it, the base is origin/main. The
// package script runs this file in apps/frontend; Git reports only files below
// the working directory.
import { execFileSync } from 'node:child_process';
import { ESLint } from 'eslint';

const git = (...args) => execFileSync('git', args, { encoding: 'utf8' });
// NUL separation preserves spaces and brackets in route paths.
const gitFiles = (...args) =>
  git(...args, '-z')
    .split('\0')
    .filter(Boolean);

const base = git('merge-base', process.env.GEORDI_BASE_SHA || 'origin/main', 'HEAD').trim();
const changed = new Set([
  ...gitFiles('diff', '--name-only', '--relative', '--diff-filter=d', base),
  ...gitFiles('ls-files', '--others', '--exclude-standard')
]);

// ESLint lints the complete directory when the file list is empty. It takes
// existing paths literally and, without ignore warnings, leaves out files that
// the configuration does not cover.
const eslint = new ESLint({ warnIgnored: false });
const results = changed.size > 0 ? await eslint.lintFiles([...changed]) : [];

if (results.length === 0) {
  console.log(`No lintable frontend files changed since ${base.slice(0, 10)}.`);
} else {
  const output = await (await eslint.loadFormatter()).format(results);
  if (output) console.log(output);
  const failed = results.filter((result) => result.errorCount > 0).length;
  console.log(`ESLint: ${results.length} changed files checked, ${failed} with errors.`);
  if (failed > 0) process.exitCode = 1;
}
