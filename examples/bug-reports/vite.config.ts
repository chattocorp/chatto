import { sveltekit } from '@sveltejs/kit/vite';
import tailwindcss from '@tailwindcss/vite';
import { defineConfig } from 'vitest/config';

export default defineConfig({
  envPrefix: 'PUBLIC_',
  plugins: [tailwindcss(), sveltekit()],
  // Keep the generated protocol classes in a separate, cacheable asset.
  build: {
    rolldownOptions: {
      output: { codeSplitting: { groups: [{ name: 'protocol', test: /packages\/api-types\// }] } }
    }
  },
  test: { include: ['src/**/*.test.ts'] }
});
