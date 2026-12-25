// SPDX-FileCopyrightText: 2026 ChattoCorp GmbH
// SPDX-License-Identifier: AGPL-3.0-or-later

// Give each development data root its own loopback credential. Only the
// verifier goes to the server. The CLI reads the private file directly.
import { createHash, randomBytes } from 'node:crypto';
import { mkdirSync, readFileSync, lstatSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';

const root = process.env.CHATTO_DEV_DATA_ROOT;
const file = join(root, 'dev-api.key');
mkdirSync(root, { recursive: true });
try {
  writeFileSync(file, 'cht_SK_' + randomBytes(32).toString('base64url'), {
    flag: 'wx',
    mode: 0o600
  });
} catch (error) {
  if (error.code !== 'EEXIST') throw error;
}
const info = lstatSync(file);
if (!info.isFile() || (info.mode & 0o077) !== 0)
  throw new Error('dev-api.key must be a private regular file');
const key = readFileSync(file, 'utf8');
if (!/^cht_SK_[A-Za-z0-9_-]{43}$/.test(key)) throw new Error('Invalid dev-api.key');
const digest = createHash('sha256').update(key).digest('hex');
process.stdout.write(
  JSON.stringify([
    { name: 'dev-cli', key_hash: 'sha256:' + digest, allowed_cidrs: ['127.0.0.1/32', '::1/128'] }
  ])
);
