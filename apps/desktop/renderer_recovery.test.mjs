import assert from 'node:assert/strict';
import { EventEmitter } from 'node:events';
import { mkdtempSync, readFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { test } from 'node:test';
import { setImmediate } from 'node:timers/promises';
import { configureBackgroundWindow } from './background.mjs';
import { loadMainRenderer } from './renderer_recovery.mjs';

function fixture(t) {
  const directory = mkdtempSync(path.join(tmpdir(), 'chatto-recovery-'));
  t.after(() => rmSync(directory, { recursive: true, force: true }));
  const logFile = path.join(directory, 'exit.json');
  const app = new EventEmitter();
  const autoUpdater = new EventEmitter();
  const window = new EventEmitter();
  const contents = new EventEmitter();
  const loads = [];
  const prompts = [];
  const initialURL = 'chatto://desktop/chat/example';
  window.webContents = contents;
  window.isDestroyed = contents.isDestroyed = () => false;
  contents.getURL = () => initialURL + '/room';
  window.loadURL = async (url) => loads.push(url);
  const { isQuitting } = configureBackgroundWindow({ app, autoUpdater, window });
  app.quit = () => app.emit('before-quit');
  const dialog = { showMessageBox: () => new Promise((resolve) => prompts.push(resolve)) };
  let time = 0;
  loadMainRenderer({ window, initialURL, isQuitting, app, dialog, logFile, now: () => time });
  assert.deepEqual(loads, [initialURL]);
  loads.length = 0;
  function exit(reason = 'killed') {
    contents.emit('render-process-gone', {}, { reason, exitCode: 9, extra: 'private' });
    return setImmediate();
  }
  return {
    app,
    autoUpdater,
    window,
    contents,
    loads,
    prompts,
    exit,
    logFile,
    isQuitting,
    advance: () => (time += 60_000)
  };
}

test('a killed renderer reloads its route without showing the window or logging the URL', async (t) => {
  const { loads, exit, logFile, advance } = fixture(t);
  await exit();
  assert.deepEqual(loads, ['chatto://desktop/chat/example/room']);
  advance();
  await exit('oom');
  assert.equal(loads.length, 2);
  const { time, ...details } = JSON.parse(readFileSync(logFile, 'utf8'));
  assert.ok(Number.isFinite(Date.parse(time)));
  assert.deepEqual(details, { reason: 'oom', exitCode: 9 });
});

test('early exits retry the bundled origin once and then require a user choice', async (t) => {
  const { contents, loads, prompts, exit, isQuitting } = fixture(t);
  contents.getURL = () => '';
  await exit('launch-failed');
  await exit('crashed');
  assert.deepEqual(loads, ['chatto://desktop']);
  prompts.shift()({ response: 0 });
  await setImmediate();
  assert.deepEqual(loads, ['chatto://desktop', 'chatto://desktop']);
  await exit();
  prompts.shift()({ response: 1 });
  await setImmediate();
  assert.ok(isQuitting());
});

test('a failed reload offers recovery and ignores a late answer after quit', async (t) => {
  const { window, app, prompts, exit, loads } = fixture(t);
  window.loadURL = async () => {
    throw new Error('load failed');
  };
  await exit();
  await setImmediate();
  app.quit();
  window.loadURL = async (url) => loads.push(url);
  prompts.shift()({ response: 0 });
  await setImmediate();
  assert.deepEqual(loads, []);
});

test('a clean exit needs recovery only if there is no replacement renderer', async (t) => {
  const { contents, loads, exit } = fixture(t);
  contents.getOSProcessId = () => 123;
  await exit('clean-exit');
  assert.deepEqual(loads, []);
  contents.getOSProcessId = () => 0;
  await exit('clean-exit');
  assert.deepEqual(loads, ['chatto://desktop/chat/example/room']);
});

test('destruction, quit and update installation suppress recovery', async (t) => {
  const { app, autoUpdater, window, loads, prompts, exit } = fixture(t);
  const pending = exit();
  window.isDestroyed = () => true;
  await pending;
  window.isDestroyed = () => false;
  autoUpdater.emit('before-quit-for-update');
  await exit();
  app.quit();
  await exit();
  assert.deepEqual(loads, []);
  assert.deepEqual(prompts, []);
});
