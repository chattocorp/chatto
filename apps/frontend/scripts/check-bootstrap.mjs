// SPDX-FileCopyrightText: 2026 ChattoCorp GmbH
// SPDX-License-Identifier: Apache-2.0

// Check the adapted SPA output: concurrent SvelteKit sync commands can give
// the HTML and client different payload identifiers, which prevents startup.
import { readdirSync, readFileSync } from 'node:fs';
import { Script } from 'node:vm';
import { resolve } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';

/**
 * Require the client payload identifier to match the SPA bootstrap script.
 * @param {string} html The generated SPA fallback.
 * @param {Iterable<{ file: string, source: string }>} scripts Generated client scripts.
 * @throws {Error} If the payload is missing or uses different identifiers.
 */
export function checkBootstrap(html, scripts) {
  const identifier = /\b(__sveltekit_[a-z0-9]+)\s*=/.exec(html)?.[1];
  if (!identifier) throw new Error('SPA HTML has no SvelteKit payload identifier');

  // Kit 3 passes the payload to the imported runtime in the HTML itself.
  const init = /\bkit\.init\((__sveltekit_[a-z0-9]+)\)/.exec(html)?.[1];
  if (!init) throw new Error('SPA HTML has no SvelteKit initializer');
  if (init !== identifier)
    throw new Error(`kit.init requires ${init}, but SPA HTML defines ${identifier}`);

  const entries = new Set();
  for (const name of ['start', 'app']) {
    const file = new RegExp(`import\\("/_app/immutable/(entry/${name}\\.[^"]+\\.js)"\\)`).exec(
      html
    )?.[1];
    if (!file) throw new Error(`SPA HTML has no ${name} entry`);
    entries.add(file);
  }
  for (const { file, source } of scripts) {
    entries.delete(file);
    for (const [, required] of source.matchAll(/\bglobalThis\.(__sveltekit_[a-z0-9]+)\b/g)) {
      if (required !== identifier) {
        throw new Error(
          `${file} requires ${required}, but SPA HTML defines ${identifier}. ` +
            'Run frontend sync, checks, tests, and builds in sequence, then rebuild.'
        );
      }
    }
  }
  if (entries.size) throw new Error(`Missing client entries: ${[...entries].join(', ')}`);
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const buildRoot = fileURLToPath(new URL('../build/', import.meta.url));
  const clientRoot = resolve(buildRoot, '_app/immutable');
  const scripts = readdirSync(clientRoot, { recursive: true, encoding: 'utf8' })
    .filter((file) => file.endsWith('.js'))
    .map((file) => ({ file, source: readFileSync(resolve(clientRoot, file), 'utf8') }));
  checkBootstrap(readFileSync(resolve(buildRoot, '200.html'), 'utf8'), scripts);
  // Push registration uses a classic worker in production. Reject module syntax.
  new Script(readFileSync(resolve(buildRoot, 'service-worker.js'), 'utf8'), {
    filename: 'service-worker.js'
  });
  console.log('bootstrap HTML and client payload match  PASS');
}
