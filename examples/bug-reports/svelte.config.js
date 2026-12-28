import { createHash } from 'node:crypto';
import adapter from '@sveltejs/adapter-static';
import { vitePreprocess } from '@sveltejs/vite-plugin-svelte';
import { loadEnv } from 'vite';

// SvelteKit renders this fixed style on its screen-reader announcement region.
const announcerStyle =
  'position: absolute; left: 0; top: 0; clip: rect(0 0 0 0); clip-path: inset(50%); overflow: hidden; white-space: nowrap; width: 1px; height: 1px';
const announcerHash = createHash('sha256').update(announcerStyle).digest('base64');

const env = loadEnv(process.env.NODE_ENV || 'development', process.cwd(), 'PUBLIC_');
const server = new URL(env.PUBLIC_CHATTO_SERVER || 'https://chat.chatto.run');
const socket = new URL(server.origin);
socket.protocol = server.protocol === 'https:' ? 'wss:' : 'ws:';

/** @type {import('@sveltejs/kit').Config} */
const config = {
  preprocess: vitePreprocess(),
  compilerOptions: { runes: true },
  kit: {
    adapter: adapter(),
    csp: {
      mode: 'hash',
      directives: {
        'default-src': ['self'],
        'base-uri': ['none'],
        'object-src': ['none'],
        'frame-src': ['none'],
        // Also set this as a response header on the static host (see README).
        'frame-ancestors': ['none'],
        'form-action': ['none'],
        'script-src': ['self'],
        'style-src': ['self'],
        'style-src-attr': ['unsafe-hashes', `sha256-${announcerHash}`],
        'connect-src': ['self', server.origin, socket.origin],
        'img-src': ['self', 'data:', server.origin]
      }
    }
  }
};
export default config;
