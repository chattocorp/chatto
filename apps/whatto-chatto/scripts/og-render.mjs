// Takes the picture of the link preview image: the page `/og-image` of the
// built site, written to `static/og.png`.
//
//   pnpm build && pnpm og:render
//
// The script starts `vite preview` and a headless Chromium of Playwright,
// which the web app of this repository installs for its tests. Commit the
// new `static/og.png`, then build again so that the site contains it.
import { spawn, spawnSync } from 'node:child_process';

const port = process.env.PORT ?? '4179';
const url = `http://127.0.0.1:${port}/og-image`;

const preview = spawn('vite', ['preview', '--port', port, '--strictPort', '--host', '127.0.0.1'], {
  stdio: 'ignore'
});

try {
  // Wait until the preview server answers.
  for (let attempt = 0; ; attempt++) {
    try {
      if ((await fetch(url)).ok) break;
    } catch {
      // The server has not started yet.
    }
    if (attempt > 50) throw new Error(`The preview server did not answer at ${url}.`);
    await new Promise((resolve) => setTimeout(resolve, 200));
  }

  const result = spawnSync(
    'pnpm',
    [
      '--filter',
      'chatto-frontend',
      'exec',
      'playwright',
      'screenshot',
      '--viewport-size=1200,630',
      '--color-scheme=light',
      '--wait-for-timeout=1500',
      url,
      `${process.cwd()}/static/og.png`
    ],
    { stdio: 'inherit' }
  );
  process.exitCode = result.status ?? 1;
} finally {
  preview.kill();
}
