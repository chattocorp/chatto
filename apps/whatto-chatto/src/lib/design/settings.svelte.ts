// The appearance settings of the design-system tour. They are the settings
// that the Chatto web app offers in App Preferences → Appearance. The app
// applies them as attributes of the root element, and so does the tour, in
// each frame.

/** The accent colours of the web app, with a colour for the button of the tour. */
export const ACCENTS = [
  { value: 'cyan', label: 'Cyan', swatch: '#0ea5e9' },
  { value: 'blue', label: 'Blue', swatch: '#3b82f6' },
  { value: 'teal', label: 'Teal', swatch: '#14b8a6' },
  { value: 'green', label: 'Green', swatch: '#22c55e' },
  { value: 'amber', label: 'Amber', swatch: '#f59e0b' },
  { value: 'orange', label: 'Orange', swatch: '#f97316' },
  { value: 'pink', label: 'Pink', swatch: '#ec4899' },
  { value: 'violet', label: 'Violet', swatch: '#8b5cf6' },
  { value: 'grey', label: 'Grey', swatch: '#737373' }
] as const;

/** The surface tones of the web app. */
export const TONES = [
  'neutral',
  'stone',
  'taupe',
  'clay',
  'olive',
  'forest',
  'mist',
  'gray',
  'slate',
  'midnight',
  'mauve',
  'plum'
] as const;

/** The appearance of the frames. */
export interface DesignSettings {
  theme: 'light' | 'dark';
  accent: (typeof ACCENTS)[number]['value'];
  tone: (typeof TONES)[number];
  /** From 0 (flat) to 100 (very 3D). The web app starts at 50. */
  depth: number;
}

/** The settings of a new web app, in the light theme. */
export const DEFAULTS: DesignSettings = {
  theme: 'light',
  accent: 'cyan',
  tone: 'neutral',
  depth: 50
};

/** The settings that the controls of the tour change. Each frame follows them. */
export const settings = $state<DesignSettings>({ ...DEFAULTS });

/** Applies the settings to the root element of a document, as the web app does. */
export function applySettings(root: HTMLElement, value: DesignSettings = settings) {
  root.dataset.theme = value.theme;
  root.dataset.accent = value.accent;
  root.dataset.lightTone = value.tone;
  root.dataset.darkTone = value.tone;
  root.dataset.motion = 'full';
  root.style.setProperty('--depth-level', String(value.depth));
}
