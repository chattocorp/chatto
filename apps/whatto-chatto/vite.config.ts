import { sveltekit } from '@sveltejs/kit/vite';
import tailwindcss from '@tailwindcss/vite';
import { fileURLToPath } from 'node:url';
import type { Plugin } from 'vite';
import { defineConfig } from 'vitest/config';

const frontendSource = fileURLToPath(new URL('../frontend/src/', import.meta.url));
const ownLib = fileURLToPath(new URL('./src/lib/', import.meta.url));

/**
 * The design-system tour imports components of the Chatto web app. Those
 * files import their own modules through `$lib`. In this app, `$lib` means
 * `src/lib` of this app, and Vite applies that alias before a plugin sees the
 * import. This plugin sends such an import to the library of the web app when
 * the importing file is a file of the web app.
 */
function chattoFrontendLib(): Plugin {
  return {
    name: 'whatto-chatto:frontend-lib',
    enforce: 'pre',
    async resolveId(source, importer, options) {
      if (!importer?.startsWith(frontendSource)) return null;
      const path = source.startsWith('$lib/')
        ? source.slice('$lib/'.length)
        : source.startsWith(ownLib)
          ? source.slice(ownLib.length)
          : null;
      if (path === null) return null;
      return this.resolve(`${frontendSource}lib/${path}`, importer, { ...options, skipSelf: true });
    }
  };
}

// A static site. It reads the records and the glossary from `docs/` in the
// repository at build time, so the site and the repository always agree.
export default defineConfig({
  plugins: [chattoFrontendLib(), tailwindcss(), sveltekit()],
  server: { fs: { allow: ['../../docs', '../frontend', '../../packages'] } },
  test: { pool: 'threads', include: ['src/**/*.test.ts'] }
});
