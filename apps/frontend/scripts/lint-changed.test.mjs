// Runs the changed-file lint against a real Git history and ESLint configuration.
import assert from 'node:assert/strict';
import { execFileSync, spawnSync } from 'node:child_process';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import path from 'node:path';
import test from 'node:test';
import { fileURLToPath } from 'node:url';

const script = fileURLToPath(new URL('./lint-changed.mjs', import.meta.url));
const scratch = fileURLToPath(new URL('../../../.context', import.meta.url));

// Git hooks export variables such as GIT_DIR, which would redirect the fixture
// to the caller's repository. User settings, such as signing, can break commits.
const cleanEnv = {
  ...Object.fromEntries(Object.entries(process.env).filter(([name]) => !name.startsWith('GIT_'))),
  GIT_CONFIG_GLOBAL: '/dev/null',
  GIT_CONFIG_NOSYSTEM: '1'
};

test('lints exactly the changed files that ESLint covers', (t) => {
  mkdirSync(scratch, { recursive: true });
  const root = mkdtempSync(path.join(scratch, 'lint-changed-test-'));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const app = path.join(root, 'app');
  const git = (...args) =>
    execFileSync('git', args, { cwd: root, encoding: 'utf8', env: cleanEnv }).trim();
  const write = (file, content) => {
    mkdirSync(path.dirname(path.join(root, file)), { recursive: true });
    writeFileSync(path.join(root, file), content);
  };
  const commit = () => {
    git('add', '.');
    git('-c', 'user.name=Test', '-c', 'user.email=test@example.invalid', 'commit', '-qm', 'test');
  };

  git('init', '-q');
  write('app/eslint.config.js', "export default [{ rules: { 'no-var': 'error' } }];\n");
  write('app/package.json', '{"type":"module"}\n');
  write('app/unchanged.js', 'var unchanged;\n');
  write('app/deleted.js', 'var deleted;\n');
  write('app/staged.js', 'let staged;\n');
  write('app/unstaged.js', 'let unstaged;\n');
  commit();
  const base = git('rev-parse', 'HEAD');
  const run = () =>
    spawnSync(process.execPath, [script], {
      cwd: app,
      encoding: 'utf8',
      env: { ...cleanEnv, GEORDI_BASE_SHA: base }
    });

  const empty = run();
  assert.equal(empty.status, 0, empty.stderr);
  assert.match(empty.stdout, /No lintable frontend files changed/);

  write('app/[id] with space/committed.js', 'var committed;\n');
  commit();
  write('app/staged.js', 'var staged;\n');
  git('add', '.');
  write('app/unstaged.js', 'var unstaged;\n');
  write('app/untracked.js', 'var untracked;\n');
  write('app/notes.md', 'var notes;\n');
  write('outside.js', 'var outside;\n');
  rmSync(path.join(app, 'deleted.js'));

  const failed = run();
  assert.equal(failed.status, 1, failed.stderr);
  assert.match(failed.stdout, /4 changed files checked, 4 with errors/);
  for (const file of ['[id] with space/committed.js', 'staged.js', 'unstaged.js', 'untracked.js']) {
    assert.ok(failed.stdout.includes(path.join(app, file)), file);
  }
});
