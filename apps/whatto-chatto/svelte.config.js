import adapter from '@sveltejs/adapter-static';
import { vitePreprocess } from '@sveltejs/vite-plugin-svelte';

/** @type {import('@sveltejs/kit').Config} */
const config = {
  preprocess: vitePreprocess(),
  compilerOptions: { runes: true },
  kit: {
    // The web server sends `404.html` for an address that has no page.
    adapter: adapter({ fallback: '404.html' }),
    alias: {
      // The design-system tour shows the real components of the Chatto web app.
      $chatto: '../frontend/src/lib'
    },
    prerender: {
      // A record can link to a heading of another record. The site makes
      // heading IDs with the GitHub rule, but a stale anchor in a record must
      // not stop the build.
      handleMissingId: 'warn'
    }
  }
};

export default config;
