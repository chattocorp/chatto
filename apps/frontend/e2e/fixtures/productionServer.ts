import { spawn } from 'child_process';
import type { TestInfo } from '@playwright/test';
import { startServer, type ServerInfo } from './server';

export interface ProductionUser {
  login: string;
  displayName: string;
  password: string;
  roles?: string[];
}

/**
 * Start an unmodified production Chatto executable with an isolated embedded
 * NATS store and first-run setup.
 */
export function startProductionServer(
  testInfo: TestInfo,
  executablePath: string,
  instanceId: string,
  portOffset: number,
  hostname = 'localhost'
): Promise<ServerInfo> {
  return startServer(testInfo, {
    executablePath,
    hostname,
    instanceId,

    portOffset
  });
}

/** Create a test account through the public API. */
export async function createProductionUser(
  server: ServerInfo,
  user: ProductionUser
): Promise<void> {
  // The supported stable release predates system keys. Its public setup
  // service creates the first owner on this fresh, isolated server.
  if (!server.systemKey) {
    const response = await fetch(
      `http://127.0.0.1:${server.port}/api/connect/chatto.auth.v1.ServerSetupService/CompleteSetup`,
      {
        method: 'POST',
        redirect: 'error',
        headers: { 'Content-Type': 'application/json', 'Connect-Protocol-Version': '1' },
        body: JSON.stringify({
          serverName: 'Compatibility',
          login: user.login,
          password: user.password,
          displayName: user.displayName
        })
      }
    );
    if (!response.ok) throw new Error(`Setup failed with HTTP ${response.status}`);
    return;
  }
  const args = [
    'user',
    'create',
    '--login',
    user.login,
    '--display-name',
    user.displayName,
    '--password-stdin'
  ];
  for (const role of user.roles ?? ['owner']) {
    args.push('--role', role);
  }

  await new Promise<void>((resolve, reject) => {
    const child = spawn(server.executablePath, args, {
      env: {
        ...process.env,
        CHATTO_SERVER_URL: `http://127.0.0.1:${server.port}`,
        CHATTO_API_KEY: server.systemKey
      },
      stdio: ['pipe', 'ignore', 'ignore']
    });
    child.once('error', reject);
    child.once('close', (code) => {
      if (code === 0) {
        resolve();
        return;
      }
      reject(new Error(`chatto user create exited with code ${code}`));
    });
    child.stdin.end(`${user.password}\n`);
  });
}
