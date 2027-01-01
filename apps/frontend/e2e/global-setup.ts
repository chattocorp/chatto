import { execSync } from 'child_process';
import path from 'node:path';

/**
 * Build once before workers start. Shards select cross-product builds from
 * their test list. Outside the sharder, mise test-e2e builds Runling and
 * this hook keeps Authling up to date for direct Playwright runs.
 */
export default function globalSetup() {
  execSync('mise build-e2e-server', { stdio: 'inherit', cwd: process.cwd() });
  if (process.env.E2E_BUILD_AUTHLING !== 'false') {
    execSync('mise build', {
      stdio: 'inherit',
      cwd: path.resolve(process.cwd(), '../../authling')
    });
  }
  if (process.env.E2E_BUILD_RUNLING_BOT === 'true') {
    execSync('mise build-runling-bot', { stdio: 'inherit', cwd: process.cwd() });
  }
}
