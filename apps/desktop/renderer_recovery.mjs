import { writeFileSync } from 'node:fs';
import { APP_ORIGIN } from './frontend_protocol.mjs';
import { hasAppOrigin } from './security.mjs';

/**
 * Load the bundled frontend and recover the same window after renderer loss.
 * Keep the existing webContents, preload bindings, and background visibility.
 */
export function loadMainRenderer({
  window,
  initialURL,
  isQuitting,
  app,
  dialog,
  logFile,
  now = () => performance.now()
}) {
  const contents = window.webContents;
  let lastAttempt = -Infinity;
  let generation = 0;
  let prompting = false;
  const stopped = () => isQuitting() || window.isDestroyed() || contents.isDestroyed();

  async function prompt() {
    if (stopped() || prompting) return;
    prompting = true;
    // A standalone native dialog works even before the window's first paint.
    const { response } = await dialog.showMessageBox({
      type: 'error',
      message: 'Chatto could not keep the main window open.',
      detail: 'Reload the window or quit Chatto.',
      buttons: ['Reload', 'Quit'],
      defaultId: 0,
      cancelId: 1
    });
    prompting = false;
    if (stopped()) return;
    if (response === 0) recover();
    else app.quit();
  }

  function load(url) {
    const attempt = ++generation;
    window.loadURL(url).catch((error) => {
      // Navigation can supersede a load. An exit also owns its own retry.
      if (attempt === generation && error.code !== 'ERR_ABORTED') void prompt();
    });
  }

  function recover() {
    lastAttempt = now();
    const url = contents.getURL();
    load(hasAppOrigin(url) ? url : APP_ORIGIN);
  }

  function recordExit(reason, exitCode) {
    const record = JSON.stringify({ time: new Date().toISOString(), reason, exitCode });
    console.error('[main renderer]', record);
    try {
      // Retain only the latest exit. Never persist URLs or navigation errors.
      writeFileSync(logFile, record, { mode: 0o600 });
    } catch {
      // Profile storage failure must not block recovery.
    }
  }

  contents.on('render-process-gone', (_event, { reason, exitCode }) => {
    if (stopped()) return;
    // Let Electron finish teardown and other listeners release renderer state.
    const exit = ++generation;
    setImmediate(() => {
      if (exit !== generation || stopped()) return;
      // A clean exit can leave the window empty. Leave a replacement renderer alone.
      if (reason === 'clean-exit' && contents.getOSProcessId() > 0) return;
      recordExit(reason, exitCode);
      if (prompting) return;
      if (now() - lastAttempt < 60_000) void prompt();
      else recover();
    });
  });
  load(initialURL);
}
