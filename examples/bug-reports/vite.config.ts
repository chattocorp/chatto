import { sveltekit } from '@sveltejs/kit/vite';
import tailwindcss from '@tailwindcss/vite';
import { defineConfig } from 'vitest/config';

export default defineConfig({
  envPrefix: 'PUBLIC_',
  plugins: [tailwindcss(), sveltekit()],
  test: { include: ['src/**/*.test.ts'] }
});
