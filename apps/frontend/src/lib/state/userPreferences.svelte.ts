/**
 * App Preferences store.
 *
 * Stores user preferences in localStorage for persistence across sessions.
 * These are app-local preferences that don't need server sync.
 */

import {
  type NotificationSoundFilters,
  type NotificationSoundId,
  defaultNotificationSoundFilters,
  defaultSoundId,
  notificationSounds
} from '$lib/audio/notificationSounds';
import { Codecs, globalSlot } from '@chatto/client/storage/slot';
import { Capacitor } from '@capacitor/core';
import { MediaQuery } from 'svelte/reactivity';
import {
  applyAnimationPreference,
  isAnimationPreference,
  type AnimationPreference
} from '$lib/dom/motionPreference';
/** Curated app-wide accents. Keep the first-paint allowlist in app.html in sync. */
export const accentColors = [
  'blue',
  'cyan',
  'teal',
  'green',
  'amber',
  'orange',
  'pink',
  'violet',
  'grey'
] as const;

export type AccentColor = (typeof accentColors)[number];

/** Preserve the familiar cyan when the stored choice is absent or invalid. */
export const defaultAccentColor: AccentColor = 'cyan';

/** Only known palette names may select an application accent. */
export function isAccentColor(value: unknown): value is AccentColor {
  return typeof value === 'string' && accentColors.includes(value as AccentColor);
}

/** Apply the palette without changing the user's light/dark theme. */
export function applyAccentColor(value: AccentColor): void {
  if (typeof document === 'undefined') return;
  document.documentElement.dataset.accent = isAccentColor(value) ? value : defaultAccentColor;
}

/**
 * Curated neutral ramps for backgrounds, surfaces, borders, and text. Keep the
 * first-paint allowlist in app.html and the CSS tone blocks in src/styles/themes.css in sync.
 */
export const surfaceTones = [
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

export type SurfaceTone = (typeof surfaceTones)[number];

/** Defaults reproduce the original palette: cool gray in light, pure neutral in dark. */
export const defaultSurfaceTones: Readonly<Record<EffectiveTheme, SurfaceTone>> = {
  light: 'gray',
  dark: 'neutral'
};

/** Only known tone names may select the application surface ramp. */
export function isSurfaceTone(value: unknown): value is SurfaceTone {
  return typeof value === 'string' && surfaceTones.includes(value as SurfaceTone);
}

/**
 * Apply both tone choices. CSS selects the one that matches the active theme,
 * so theme changes need no further call.
 */
export function applySurfaceTones(tones: Record<EffectiveTheme, SurfaceTone>): void {
  if (typeof document === 'undefined') return;
  const root = document.documentElement;
  root.dataset.lightTone = isSurfaceTone(tones.light) ? tones.light : defaultSurfaceTones.light;
  root.dataset.darkTone = isSurfaceTone(tones.dark) ? tones.dark : defaultSurfaceTones.dark;
  syncLoadingPalettes();
  syncShellColor();
}

/** Resolved tone colours that app.html paints before the stylesheet loads. */
export interface LoadingPalette {
  background: string;
  highlight: string;
  text: string;
  /** Base surface, used as the first-paint browser theme colour. */
  surface: string;
}

type LoadingPalettes = Record<EffectiveTheme, LoadingPalette> & {
  /**
   * Tones that produced the colours. app.html ignores a palette whose tones no
   * longer match the saved preferences, for example after another app version
   * changed the tones without updating this record.
   */
  tones: Record<EffectiveTheme, string>;
};

/** Tone steps behind each startup colour. Keep them aligned with app.html. */
const loadingPaletteSteps: Readonly<Record<EffectiveTheme, Record<keyof LoadingPalette, number>>> =
  {
    light: { background: 100, highlight: 400, text: 600, surface: 200 },
    dark: { background: 900, highlight: 700, text: 300, surface: 800 }
  };

const hexColorPattern = /^#[0-9a-f]{6}$/;

function isLoadingPalettes(value: unknown): value is LoadingPalettes {
  const tones = isRecord(value) ? value.tones : undefined;
  return (['light', 'dark'] as const).every((theme) => {
    const palette = isRecord(value) ? value[theme] : undefined;
    return (
      isRecord(tones) &&
      isSurfaceTone(tones[theme]) &&
      isRecord(palette) &&
      Object.keys(loadingPaletteSteps[theme]).every((name) => {
        const color = palette[name];
        return typeof color === 'string' && hexColorPattern.test(color);
      })
    );
  });
}

/**
 * app.html reads this slot directly, so keep its key and shape stable. The
 * stored colours are derived from the tones and the stylesheet, not user input.
 */
const loadingPaletteSlot = globalSlot<LoadingPalettes | null>(
  'loading-palette',
  null,
  Codecs.json<LoadingPalettes | null>(isLoadingPalettes)
);

/**
 * Save the startup colours of both chosen tones, resolved through a hidden
 * sample with the same scope that the tone picker uses. Does nothing before
 * the stylesheet defines the tone ramp.
 */
function syncLoadingPalettes(): void {
  const root = document.documentElement;
  if (!getComputedStyle(root).getPropertyValue('--tone-100').trim()) return;
  const probe = document.createElement('span');
  probe.hidden = true;
  (document.body ?? root).append(probe);
  try {
    const palettes = {} as LoadingPalettes;
    for (const theme of ['light', 'dark'] as const) {
      probe.dataset.toneTheme = theme;
      probe.dataset.tone = theme === 'dark' ? root.dataset.darkTone : root.dataset.lightTone;
      const palette = {} as LoadingPalette;
      for (const [name, step] of Object.entries(loadingPaletteSteps[theme])) {
        // Mixing a colour with itself in sRGB serialises it as `color(srgb r g b)`.
        // Unlike canvas readback, fingerprinting protection does not alter it.
        probe.style.color = `color-mix(in srgb, var(--tone-${step}), var(--tone-${step}))`;
        const color = hexFromComputedColor(getComputedStyle(probe).color);
        if (!color) return;
        palette[name as keyof LoadingPalette] = color;
      }
      palettes[theme] = palette;
    }
    palettes.tones = {
      light: root.dataset.lightTone ?? defaultSurfaceTones.light,
      dark: root.dataset.darkTone ?? defaultSurfaceTones.dark
    };
    loadingPaletteSlot.set(palettes);
  } finally {
    probe.remove();
  }
}

/** Convert a computed opaque `color(srgb r g b)` value to `#rrggbb`. */
export function hexFromComputedColor(value: string): string | null {
  const match = /^color\(srgb (\S+) (\S+) ([^\s)]+)\)$/.exec(value);
  if (!match) return null;
  const channels = match
    .slice(1)
    .map((channel) => Math.round(Math.max(0, Math.min(1, Number(channel))) * 255));
  if (channels.some(Number.isNaN)) return null;
  return `#${channels.map((channel) => channel.toString(16).padStart(2, '0')).join('')}`;
}

/**
 * App-wide bevel strength in percent, in 10% steps. 0, 50, and 100 match the
 * former Flat, Kinda 3D, and Very 3D modes. Keep app.html in sync.
 */
export const surfaceDepthStep = 10;
/** The native mobile apps start flat; browser/PWA and desktop retain the Kinda 3D default. */
export const defaultSurfaceDepth = Capacitor.isNativePlatform() ? 0 : 50;

/** Former named modes, migrated from earlier saved preferences. */
const legacySurfaceDepths: Readonly<Record<string, number>> = {
  flat: 0,
  '3d': 50,
  'very-3d': 100
};

/** Reject unknown levels from stored preferences or external callers. */
export function isSurfaceDepth(value: unknown): value is number {
  return (
    typeof value === 'number' &&
    Number.isInteger(value) &&
    value >= 0 &&
    value <= 100 &&
    value % surfaceDepthStep === 0
  );
}

/** Read a saved depth level, migrating the former named modes. */
function storedSurfaceDepth(value: unknown): number {
  if (isSurfaceDepth(value)) return value;
  if (typeof value === 'string' && Object.hasOwn(legacySurfaceDepths, value)) {
    return legacySurfaceDepths[value];
  }
  return defaultSurfaceDepth;
}

/** Apply bevel strength without changing the palette or light/dark theme. */
export function applySurfaceDepth(value: number): void {
  if (typeof document === 'undefined') return;
  const level = isSurfaceDepth(value) ? value : defaultSurfaceDepth;
  document.documentElement.style.setProperty('--depth-level', String(level));
}

/** Keep the saved 20–40 scale so existing browser choices survive the UI label change. */
export const defaultContrastAge = 30;
/** The slider moves in 10% steps. Keep app.html in sync. */
export const contrastAgeStep = 2;

/** Reject invalid values from storage and callers before applying CSS percentages. */
export function isContrastAge(value: unknown): value is number {
  return (
    typeof value === 'number' &&
    Number.isFinite(value) &&
    value >= 20 &&
    value <= 40 &&
    Number.isInteger(value * 2)
  );
}

/**
 * Validate a contrast value and snap it to the slider's 10% steps. Earlier
 * versions saved half steps; without snapping, the drawn grip and the native
 * thumb would disagree. Keep app.html in sync.
 */
function normalizeContrastAge(value: unknown): number {
  const age = isContrastAge(value) ? value : defaultContrastAge;
  return Math.round(age / contrastAgeStep) * contrastAgeStep;
}

/** Apply the two palette mixes without changing theme, accent, or depth. */
export function applyContrastAge(value: number): void {
  if (typeof document === 'undefined') return;
  const age = normalizeContrastAge(value);
  const root = document.documentElement;
  root.style.setProperty('--contrast-soft-mix', `${Math.max(0, 30 - age) * 10}%`);
  root.style.setProperty('--contrast-strong-mix', `${Math.max(0, age - 30) * 10}%`);
  syncShellColor();
}

/**
 * Keep the browser frame and system theme colour aligned with the active
 * palette. Uses the same rule as app.html: the saved surface of the active
 * tone, or black or white at maximum contrast.
 */
function syncShellColor(): void {
  const root = document.documentElement;
  root.style.backgroundColor = 'var(--color-surface)';
  const theme: EffectiveTheme = root.dataset.theme === 'dark' ? 'dark' : 'light';
  const veryHigh = root.style.getPropertyValue('--contrast-strong-mix') === '100%';
  const palettes = loadingPaletteSlot.get();
  const tone = theme === 'dark' ? root.dataset.darkTone : root.dataset.lightTone;
  const surface =
    palettes && palettes.tones[theme] === tone
      ? palettes[theme].surface
      : theme === 'dark'
        ? '#262626'
        : '#e5e7eb';
  const shellColor = veryHigh ? (theme === 'dark' ? '#000000' : '#ffffff') : surface;
  document
    .querySelector<HTMLMetaElement>('meta[name="theme-color"]')
    ?.setAttribute('content', shellColor);
}

export type DisplayTheme = 'system' | 'light' | 'dark';
export type ComposerEditorKind = 'visual' | 'markdown';
export type ComposerSendMode = 'enter' | 'modifier-enter';
export type ThreadPanePresentation = 'overlay' | 'split';
export type EffectiveTheme = 'light' | 'dark';

interface AppPreferences {
  animations: AnimationPreference;
  displayTheme: DisplayTheme;
  accentColor: AccentColor;
  /** Surface tone for light appearance. */
  lightSurfaceTone: SurfaceTone;
  /** Surface tone for dark appearance. */
  darkSurfaceTone: SurfaceTone;
  /** Bevel strength from 0 to 100 percent. */
  surfaceDepth: number;
  /** Neutral palette contrast; 30 preserves the original light and dark colours. */
  contrastAge: number;
  composerEditor: ComposerEditorKind;
  composerSendMode: ComposerSendMode;
  composerFormattingToolbarVisible: boolean;
  threadPanePresentation: ThreadPanePresentation;
}

export interface LegacyNotificationSoundPreferences {
  notificationSound: NotificationSoundId;
  notificationSoundFilters: NotificationSoundFilters;
}

interface StoredPreferences extends AppPreferences, LegacyNotificationSoundPreferences {}

const defaultAppPreferences: AppPreferences = {
  animations: 'automatic',
  displayTheme: 'system',
  accentColor: defaultAccentColor,
  lightSurfaceTone: defaultSurfaceTones.light,
  darkSurfaceTone: defaultSurfaceTones.dark,
  surfaceDepth: defaultSurfaceDepth,
  contrastAge: defaultContrastAge,
  composerEditor: 'markdown',
  composerSendMode: 'enter',
  composerFormattingToolbarVisible: false,
  threadPanePresentation: 'overlay'
};

const defaultStoredPreferences: StoredPreferences = {
  ...defaultAppPreferences,
  notificationSound: defaultSoundId,
  notificationSoundFilters: defaultNotificationSoundFilters
};

const slot = globalSlot(
  'preferences',
  defaultStoredPreferences,
  Codecs.json<StoredPreferences>((value): value is StoredPreferences => isRecord(value))
);

/** Check that a stored preference value can be read as an object. */
export function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null;
}

function clampNumber(value: unknown, min: number, max: number, fallback: number): number {
  if (typeof value !== 'number' || !Number.isFinite(value)) return fallback;
  if (value < min || value > max) return fallback;
  return value;
}

function isDisplayTheme(value: unknown): value is DisplayTheme {
  return value === 'system' || value === 'light' || value === 'dark';
}

function isComposerEditorKind(value: unknown): value is ComposerEditorKind {
  return value === 'visual' || value === 'markdown';
}

function isComposerSendMode(value: unknown): value is ComposerSendMode {
  return value === 'enter' || value === 'modifier-enter';
}

function isThreadPanePresentation(value: unknown): value is ThreadPanePresentation {
  return value === 'overlay' || value === 'split';
}

function getLegacyDisplayTheme(): DisplayTheme | null {
  if (typeof localStorage === 'undefined') return null;
  try {
    const legacy = localStorage.getItem('theme');
    return isDisplayTheme(legacy) && legacy !== 'system' ? legacy : null;
  } catch {
    return null;
  }
}

function getStoredDisplayTheme(): DisplayTheme | null {
  if (typeof localStorage === 'undefined') return null;
  try {
    const raw = localStorage.getItem(slot.key);
    if (!raw) return null;
    const parsed: unknown = JSON.parse(raw);
    if (!isRecord(parsed)) return null;
    return isDisplayTheme(parsed.displayTheme) ? parsed.displayTheme : null;
  } catch {
    return null;
  }
}

export function resolveDisplayTheme(theme: DisplayTheme): EffectiveTheme {
  if (theme === 'light' || theme === 'dark') return theme;
  if (typeof window === 'undefined') return 'light';
  return window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
}

export function applyDisplayTheme(theme: DisplayTheme): void {
  if (typeof document === 'undefined') return;
  const effective = resolveDisplayTheme(theme);
  const root = document.documentElement;
  root.dataset.theme = effective;
  root.style.colorScheme = effective;
  syncShellColor();
}

/** Recover valid sound filter settings and use defaults for invalid fields. */
export function normalizeNotificationSoundFilters(value: unknown): NotificationSoundFilters {
  const stored = isRecord(value) ? value : {};
  return {
    volume: clampNumber(stored.volume, 0, 2, defaultNotificationSoundFilters.volume),
    highPassHz: clampNumber(
      stored.highPassHz,
      20,
      2000,
      defaultNotificationSoundFilters.highPassHz
    ),
    lowPassHz: clampNumber(stored.lowPassHz, 800, 20000, defaultNotificationSoundFilters.lowPassHz),
    echo: clampNumber(stored.echo, 0, 100, defaultNotificationSoundFilters.echo),
    reverb: clampNumber(stored.reverb, 0, 100, defaultNotificationSoundFilters.reverb),
    crunch: clampNumber(stored.crunch, 0, 100, defaultNotificationSoundFilters.crunch)
  };
}

function loadAppPreferences(): AppPreferences {
  const stored = slot.get();
  const displayTheme =
    getStoredDisplayTheme() ?? getLegacyDisplayTheme() ?? defaultAppPreferences.displayTheme;
  return {
    displayTheme,
    animations: isAnimationPreference(stored.animations) ? stored.animations : 'automatic',
    accentColor: isAccentColor(stored.accentColor) ? stored.accentColor : defaultAccentColor,
    lightSurfaceTone: isSurfaceTone(stored.lightSurfaceTone)
      ? stored.lightSurfaceTone
      : defaultSurfaceTones.light,
    darkSurfaceTone: isSurfaceTone(stored.darkSurfaceTone)
      ? stored.darkSurfaceTone
      : defaultSurfaceTones.dark,
    surfaceDepth: storedSurfaceDepth(stored.surfaceDepth),
    contrastAge: normalizeContrastAge(stored.contrastAge),
    composerEditor: isComposerEditorKind(stored.composerEditor)
      ? stored.composerEditor
      : defaultAppPreferences.composerEditor,
    composerSendMode: isComposerSendMode(stored.composerSendMode)
      ? stored.composerSendMode
      : defaultAppPreferences.composerSendMode,
    composerFormattingToolbarVisible:
      typeof stored.composerFormattingToolbarVisible === 'boolean'
        ? stored.composerFormattingToolbarVisible
        : defaultAppPreferences.composerFormattingToolbarVisible,
    threadPanePresentation: isThreadPanePresentation(stored.threadPanePresentation)
      ? stored.threadPanePresentation
      : defaultAppPreferences.threadPanePresentation
  };
}

/**
 * Read the former global notification-sound fields while per-server slots are
 * being established. New runtime code must use ServerNotificationPreferences.
 */
export function getLegacyNotificationSoundPreferences(): LegacyNotificationSoundPreferences {
  const stored = slot.get();
  const isValidSound = notificationSounds.some((sound) => sound.id === stored.notificationSound);
  return {
    notificationSound: isValidSound ? stored.notificationSound : defaultSoundId,
    notificationSoundFilters: normalizeNotificationSoundFilters(stored.notificationSoundFilters)
  };
}

export class UserPreferencesState {
  #preferences = $state<AppPreferences>(loadAppPreferences());
  readonly #prefersDark = new MediaQuery('(prefers-color-scheme: dark)', false);
  readonly #prefersReducedMotion = new MediaQuery('(prefers-reduced-motion: reduce)', false);
  // Keep the legacy fields intact whenever App Preferences are saved so a
  // server first opened later can still migrate the user's previous sound.
  readonly #legacyNotificationSoundPreferences = getLegacyNotificationSoundPreferences();

  constructor() {
    // The HTML bootstrap handles first paint. Reapply the saved value when
    // the client store starts so hydration cannot leave the palette at default.
    applyContrastAge(this.#preferences.contrastAge);
    applyAnimationPreference(this.#preferences.animations);
    applySurfaceDepth(this.#preferences.surfaceDepth);
    this.#applySurfaceTones();
    // Read the current system theme again: the early HTML bootstrap can leave
    // a stale theme. Use the same path as a change in the appearance settings.
    applyDisplayTheme(this.#preferences.displayTheme);
  }

  get displayTheme(): DisplayTheme {
    return this.#preferences.displayTheme;
  }

  /** Browser-wide animation choice, shared by all connected servers. */
  get animations(): AnimationPreference {
    return this.#preferences.animations;
  }

  set animations(value: AnimationPreference) {
    this.#preferences.animations = isAnimationPreference(value) ? value : 'automatic';
    this.#persist();
    applyAnimationPreference(this.#preferences.animations);
  }

  /** Effective motion policy for reactive Svelte transition parameters. */
  get reducedMotion(): boolean {
    return (
      this.animations === 'disabled' ||
      (this.animations === 'automatic' && this.#prefersReducedMotion.current)
    );
  }

  set displayTheme(value: DisplayTheme) {
    const displayTheme = isDisplayTheme(value) ? value : defaultAppPreferences.displayTheme;
    this.#preferences.displayTheme = displayTheme;
    this.#persist();
    applyDisplayTheme(displayTheme);
  }

  /** The applied theme; follows system changes reactively while set to System. */
  get effectiveDisplayTheme(): EffectiveTheme {
    const theme = this.#preferences.displayTheme;
    if (theme !== 'system') return theme;
    return this.#prefersDark.current ? 'dark' : 'light';
  }

  /** Accent shared by every registered server in this browser. */
  get accentColor(): AccentColor {
    return this.#preferences.accentColor;
  }

  set accentColor(value: AccentColor) {
    const accentColor = isAccentColor(value) ? value : defaultAccentColor;
    this.#preferences.accentColor = accentColor;
    this.#persist();
    applyAccentColor(accentColor);
  }

  /** Surface tone used while the light theme is active. */
  get lightSurfaceTone(): SurfaceTone {
    return this.#preferences.lightSurfaceTone;
  }

  set lightSurfaceTone(value: SurfaceTone) {
    this.#preferences.lightSurfaceTone = isSurfaceTone(value) ? value : defaultSurfaceTones.light;
    this.#persist();
    this.#applySurfaceTones();
  }

  /** Surface tone used while the dark theme is active. */
  get darkSurfaceTone(): SurfaceTone {
    return this.#preferences.darkSurfaceTone;
  }

  set darkSurfaceTone(value: SurfaceTone) {
    this.#preferences.darkSurfaceTone = isSurfaceTone(value) ? value : defaultSurfaceTones.dark;
    this.#persist();
    this.#applySurfaceTones();
  }

  /** Bevel strength shared by all servers in this browser. */
  get surfaceDepth(): number {
    return this.#preferences.surfaceDepth;
  }

  set surfaceDepth(value: number) {
    const depth = isSurfaceDepth(value) ? value : defaultSurfaceDepth;
    this.#preferences.surfaceDepth = depth;
    this.#persist();
    applySurfaceDepth(depth);
  }

  /** App-wide palette contrast; 30 preserves the original appearance. */
  get contrastAge(): number {
    return this.#preferences.contrastAge;
  }

  set contrastAge(value: number) {
    const age = normalizeContrastAge(value);
    this.#preferences.contrastAge = age;
    this.#persist();
    applyContrastAge(age);
  }

  get composerEditor(): ComposerEditorKind {
    return this.#preferences.composerEditor;
  }

  set composerEditor(value: ComposerEditorKind) {
    this.#preferences.composerEditor = isComposerEditorKind(value)
      ? value
      : defaultAppPreferences.composerEditor;
    this.#persist();
  }

  get composerSendMode(): ComposerSendMode {
    return this.#preferences.composerSendMode;
  }

  set composerSendMode(value: ComposerSendMode) {
    this.#preferences.composerSendMode = isComposerSendMode(value)
      ? value
      : defaultAppPreferences.composerSendMode;
    this.#persist();
  }

  /** Whether message formatting controls stay visible above each composer. */
  get composerFormattingToolbarVisible(): boolean {
    return this.#preferences.composerFormattingToolbarVisible;
  }

  set composerFormattingToolbarVisible(value: boolean) {
    this.#preferences.composerFormattingToolbarVisible =
      typeof value === 'boolean' ? value : defaultAppPreferences.composerFormattingToolbarVisible;
    this.#persist();
  }

  /** How an open thread uses the available room area. */
  get threadPanePresentation(): ThreadPanePresentation {
    return this.#preferences.threadPanePresentation;
  }

  set threadPanePresentation(value: ThreadPanePresentation) {
    this.#preferences.threadPanePresentation = isThreadPanePresentation(value)
      ? value
      : defaultAppPreferences.threadPanePresentation;
    this.#persist();
  }

  #applySurfaceTones() {
    applySurfaceTones({
      light: this.#preferences.lightSurfaceTone,
      dark: this.#preferences.darkSurfaceTone
    });
  }

  #persist() {
    slot.set({
      // Keep fields that another app version saved, such as a newer preference.
      ...slot.get(),
      ...this.#preferences,
      ...this.#legacyNotificationSoundPreferences
    });
  }
}

export const userPreferences = new UserPreferencesState();
