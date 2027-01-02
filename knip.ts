import type { KnipConfig } from 'knip';

// svelte-check --tsgo resolves tsrs and the configured mapper at runtime.
const nativeSvelteCheck = ['@sveltejs/ts-content-mapper', 'tsrs'];

export default {
  // GPUix bundles its Svelte fork instead of declaring the standard package.
  // Trace script imports even when Knip cannot auto-enable its Svelte compiler.
  compilers: {
    svelte: (source: string) =>
      [...source.matchAll(/<script\b(?:[^>"']|"[^"]*"|'[^']*')*>([\s\S]*?)<\/script>/gi)]
        .map((match) => match[1] ?? '')
        .join('\n')
  },
  rules: {
    dependencies: 'error',
    devDependencies: 'error',
    files: 'error',
    unlisted: 'error',
    exports: 'off',
    types: 'off',
    enumMembers: 'off',
    namespaceMembers: 'off',
    duplicates: 'error'
  },
  ignoreBinaries: ['mise', 'playwright'],
  ignoreDependencies: ['gemoji'],
  workspaces: {
    'examples/web-app': { entry: ['callback.ts'] },
    ci: {
      // Runling loads the console configuration and workflows by path.
      entry: ['runling.config.ts', 'workflows/*.ts']
    },
    '.': {
      entry: ['tools/*.mjs', 'tools/slack/test-slack-markdown.mjs'],
      project: ['tools/**/*.mjs'],
      // These commands come from mise or the operating system.
      ignoreBinaries: ['go', 'buf', 'gofmt', 'python3'],
      ignoreDependencies: [
        // createRequire in check-server-compatibility.mjs resolves semver from the client package.
        'semver',
        // Root Prettier resolves the frontend configuration's plugins from the root working directory.
        'prettier-plugin-tailwindcss'
      ]
    },
    'apps/frontend': {
      entry: [
        'svelte.config.options.js',
        'playwright.compat.config.ts',
        'e2e/remote-compatibility.compat.ts',
        'scripts/*.mjs',
        // Knip does not trace the stylesheet import in the root Svelte layout.
        // The stylesheets import fonts, Tailwind, and the Iconify plugin.
        'src/app.css',
        // Svelte template imports and ambient Window declarations are not traced by Knip.
        'src/lib/components/messages/EntityLinkMenu.svelte',
        'src/lib/desktop/bridge.ts'
      ],
      project: [
        '.storybook/**/*.{css,js,ts}',
        'e2e/**/*.ts',
        'scripts/**/*.mjs',
        'src/**/*.{css,js,ts,svelte}'
      ],
      ignoreDependencies: ['@iconify/json', 'svelte2tsx', ...nativeSvelteCheck],
      ignoreIssues: {
        'src/lib/i18n/messages.ts': ['exports', 'types'],
        // The default settings destination intentionally aliases the profile destination.
        'e2e/routes.ts': ['duplicates']
      }
    },
    'apps/docs-website': {
      // mise and the docs image supply the Sweet release planner.
      ignoreBinaries: ['sweet'],
      entry: ['src/custom.css', 'src/routeData.ts']
    },
    'apps/whatto-chatto': {
      entry: ['scripts/*.mjs'],
      // CSS loads the icon collections.
      ignoreDependencies: ['@iconify/json']
    },
    'apps/desktop': {
      // bundle-updater.mjs passes updater_vendor.mjs to esbuild as an entry point.
      entry: ['preload.cjs', 'updater_vendor.mjs', 'scripts/*.mjs'],
      project: ['**/*.{cjs,mjs}'],
      // The Linux push-to-talk helper uses the host C compiler and GLib/X11 build flags.
      ignoreBinaries: ['xcrun', 'pwsh', 'cc', 'pkg-config']
    },
    'experimental/chatto-gpuix': {
      // GPUix loads root components by URL, outside the standard SvelteKit routes.
      entry: [
        'app.ts',
        'gallery.ts',
        'standalone.ts',
        'src/App.svelte',
        'src/Gallery.svelte',
        'tests/{app,browser-live,gallery,live,media,scale,session,threads,threads-live}.ts'
      ],
      project: ['*.{ts,js}', 'src/**/*.{ts,svelte}', 'tests/**/*.{ts,svelte}'],
      svelte: true,
      sveltekit: false
    },
    'packages/api-types': {
      ignoreDependencies: ['@bufbuild/protoc-gen-es', '@connectrpc/protoc-gen-connect-es']
    },
    'packages/translatto': {
      entry: ['src/**/*.spec.ts', 'test/**/*.ts'],
      project: ['src/**/*.ts', 'test/**/*.ts']
    },
    'examples/botto': {
      entry: ['runling.config.ts']
    },
    'examples/runling-bot': {
      entry: ['runling.config.ts']
    },
    'packages/runling': {
      // The CLI loads configs and examples by path; subprocess tests load fixtures and scripts.
      entry: ['runling.config.ts', 'examples/*.ts', 'test/fixtures/*.ts', 'scripts/*.mjs'],
      // Iconify loads this collection from icon-[lucide--...] CSS classes.
      ignoreDependencies: ['@iconify-json/lucide', ...nativeSvelteCheck],
      ignoreIssues: {
        // Tasks have a named export for composition and a default export for CLI execution.
        'examples/{ask,implement,joke,plan,research,review}.ts': ['duplicates']
      }
    }
  }
} satisfies KnipConfig;
