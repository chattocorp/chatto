// Exercise the agent hook in a disposable repository with the real Prettier CLI.
import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import {
  copyFileSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  rmSync,
  symlinkSync,
  writeFileSync
} from 'node:fs';
import path from 'node:path';
import test from 'node:test';
import { fileURLToPath } from 'node:url';

const root = fileURLToPath(new URL('../', import.meta.url));

function fixture(t) {
  mkdirSync(path.join(root, '.context'), { recursive: true });
  const dir = mkdtempSync(path.join(root, '.context/agent-format-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  mkdirSync(path.join(dir, 'tools'));
  copyFileSync(
    path.join(root, 'tools/format-agent-edits.mjs'),
    path.join(dir, 'tools/format-agent-edits.mjs')
  );
  symlinkSync(path.join(root, 'node_modules'), path.join(dir, 'node_modules'), 'dir');
  writeFileSync(path.join(dir, '.prettierrc.json'), '{}');
  const run = (input) =>
    spawnSync(process.execPath, ['tools/format-agent-edits.mjs'], {
      cwd: dir,
      input,
      encoding: 'utf8'
    });
  return { dir, run };
}

test('formats only regular files named in a patch', (t) => {
  const { dir, run } = fixture(t);
  const original = 'const value=1';
  mkdirSync(path.join(dir, 'nested'));
  symlinkSync('nested', path.join(dir, 'alias'), 'dir');
  for (const file of ['edited.js', 'nested/untouched.js', 'nested/linked.js']) {
    writeFileSync(path.join(dir, file), original);
  }
  const command = [
    '*** Update File: edited.js',
    '*** Update File: nested',
    '*** Update File: alias/linked.js'
  ].join('\n');
  const result = run(JSON.stringify({ tool_input: { command } }));
  assert.equal(result.status, 0, result.stderr);
  assert.equal(readFileSync(path.join(dir, 'edited.js'), 'utf8'), 'const value = 1;\n');
  for (const file of ['untouched.js', 'linked.js']) {
    assert.equal(readFileSync(path.join(dir, 'nested', file), 'utf8'), original);
  }
});

test('reports invalid JSON without blocking the agent or echoing input', (t) => {
  const { run } = fixture(t);
  const result = run('{"private content"');
  assert.equal(result.status, 0);
  assert.match(result.stderr, /invalid JSON/i);
  assert.doesNotMatch(result.stderr, /private content/);
});
