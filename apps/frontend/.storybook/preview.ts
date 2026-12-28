import type { Preview, Decorator } from '@storybook/sveltekit';
import { configure } from 'storybook/test';
import { themes } from 'storybook/theming';
import '@chatto/client/svelte';
import '../src/app.css';
import './storybook.css';
import { loadLocaleMessages } from '../src/lib/i18n/messages';
import { applyAnimationPreference } from '../src/lib/dom/motionPreference';
import { userPreferences } from '../src/lib/state/userPreferences.svelte';

// Stories wait for modules that load on demand, such as editors and code
// highlighting. The default of 1 second is too short when the full suite runs in
// parallel. Keep this below the Vitest test timeout, so a failed wait still
// reports its own error.
configure({ asyncUtilTimeout: 10_000 });

const prefersDark =
  typeof window !== 'undefined' && window.matchMedia?.('(prefers-color-scheme: dark)').matches;

function resolveTheme(theme: string | undefined): 'light' | 'dark' {
  if (theme === 'light' || theme === 'dark') return theme;
  return window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
}

const previewDecorator: Decorator = (story, context) => {
  if (typeof document !== 'undefined') {
    // Stories do not run the app's first-paint bootstrap or root attachment.
    applyAnimationPreference(userPreferences.animations);
    const resolved = resolveTheme(context.globals.theme as string | undefined);
    document.documentElement.dataset.theme = resolved;
    document.documentElement.dir = context.globals.direction === 'rtl' ? 'rtl' : 'ltr';
  }
  return story();
};

const preview: Preview = {
  // Stories render components directly, without the application's route loads.
  loaders: [
    async () => {
      await loadLocaleMessages('en-GB');
      return {};
    }
  ],
  parameters: {
    controls: {
      matchers: {
        color: /(background|color)$/i,
        date: /Date$/i
      }
    },
    backgrounds: { disable: true },
    a11y: {
      test: 'error'
    },
    docs: {
      // Storybook themes its own docs chrome (page bg, headings, props
      // table). Pick the preset that matches the user's OS preference at
      // load time so the chrome blends with the manager UI. The story
      // embed inside still flips with the Theme toolbar via the decorator.
      theme: prefersDark ? themes.dark : themes.light
    },
    options: {
      storySort: {
        method: 'alphabetical',
        order: ['Screens', 'Foundations', 'UI', 'GenUI', 'Features']
      }
    }
  },
  globalTypes: {
    theme: {
      description: 'Theme',
      toolbar: {
        title: 'Theme',
        icon: 'paintbrush',
        items: [
          { value: 'auto', title: 'Auto (system)', icon: 'mirror' },
          { value: 'light', title: 'Light', icon: 'sun' },
          { value: 'dark', title: 'Dark', icon: 'moon' }
        ],
        dynamicTitle: true
      }
    },
    direction: {
      description: 'Text direction',
      toolbar: {
        title: 'Direction',
        icon: 'globe',
        items: [
          { value: 'ltr', title: 'Left to right' },
          { value: 'rtl', title: 'Right to left' }
        ],
        dynamicTitle: true
      }
    }
  },
  initialGlobals: {
    theme: 'auto',
    direction: 'ltr'
  },
  decorators: [previewDecorator]
};

export default preview;
