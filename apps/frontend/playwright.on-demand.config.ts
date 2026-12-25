import { defineConfig } from '@playwright/test';
import config from './playwright.config';

export default defineConfig({
  ...config,
  metadata: { onDemandClient: true },
  testMatch: [
    'stale-websocket-reconnect.test.ts',
    'privileged-mode-recovery.test.ts',
    'realtime-sync.test.ts',
    'network-recovery.test.ts',
    'message-request-count.test.ts',
    'cross-server-dots.test.ts',
    'motd-multi-server.test.ts',
    'dm-thread-echo.test.ts',
    'account-deletion.test.ts',
    'voice-call.spec.ts'
  ]
});
