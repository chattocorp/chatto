import type { StorybookConfig } from '@storybook/sveltekit';
import { fileURLToPath } from 'node:url';

const config: StorybookConfig = {
  // Help .mdx files use MDsveX, not Storybook's React-based documentation format.
  stories: ['../src/**/*.stories.@(js|ts|svelte)'],
  addons: [
    // Vitest renders stories only. Keep the docs renderer and its React dependencies
    // out of Vite's test optimizer.
    ...(process.env.VITEST ? [] : ['@storybook/addon-docs']),
    '@storybook/addon-a11y',
    '@storybook/addon-vitest'
  ],
  framework: {
    name: '@storybook/sveltekit',
    options: {}
  },
  viteFinal(config) {
    // Storybook loads translations without the app's Vite server configuration.
    config.server = {
      ...config.server,
      fs: {
        ...config.server?.fs,
        allow: [
          ...(config.server?.fs?.allow ?? []),
          fileURLToPath(new URL('../messages', import.meta.url))
        ]
      }
    };
    // Lazy media and diagram imports must be optimized before browser tests start. A
    // dependency reload during a test can leave the Storybook runner stalled.
    config.optimizeDeps = {
      ...config.optimizeDeps,
      include: [
        ...(config.optimizeDeps?.include ?? []),
        'pele',
        'hls.js',
        'vidstack/player',
        'vidstack/player/layouts',
        'vidstack/player/ui'
      ]
    };
    return config;
  }
};
export default config;
