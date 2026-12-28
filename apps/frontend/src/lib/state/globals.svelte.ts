/**
 * App-wide global singletons.
 *
 * Small pieces of state that live for the entire app lifetime,
 * are not scoped to an instance or room, and don't use Svelte context.
 */

import { innerWidth } from 'svelte/reactivity/window';

export { appState } from './appLifecycle';

// ---------------------------------------------------------------------------
// SidebarNav — sidebar visibility state
// ---------------------------------------------------------------------------

/**
 * Controls the visibility of the inline-start sidebars (Server Gutter and RoomList).
 * Tracks the user's desktop preference separately from viewport-driven changes
 * within the current app session, so manual toggles on desktop "stick" across
 * viewport transitions without making fresh sessions start hidden.
 *
 * - Desktop: sidebar follows the current session's preference (open by default)
 * - Mobile: sidebar is always closed unless explicitly opened (overlay)
 * - Resizing back to desktop restores the user's last desktop preference
 *
 * Mobile gestures: when a swipe is in progress, `dragOffset` holds the live
 * finger delta (relative to the open position). Templates should disable
 * CSS transitions while dragging and apply the transform from `progress`.
 */
export class SidebarNavState {
  private measuredPanelWidth = $state<number | null>(null);

  /** Combined drawer width; the inset frame can be narrower than the viewport. */
  get panelWidth(): number {
    return this.measuredPanelWidth ?? innerWidth.current ?? 0;
  }

  /** The mounted sidebar row supplies its width and clears it on unmount. */
  setPanelWidth(width: number | null) {
    this.measuredPanelWidth = width;
  }

  isOpen = $state(true);
  /**
   * Live drag offset in px relative to the *open* position. Negative values
   * shift the panel toward closed; 0 = fully open. `null` means no drag is
   * in progress and CSS transitions should drive the transform.
   */
  dragOffset = $state<number | null>(null);
  private desktopOpen = $state(true);
  private _isMobile = $state(false);
  private dragBaselineOpen = false;

  constructor(initialDesktopOpen = true) {
    this.isOpen = initialDesktopOpen;
    this.desktopOpen = initialDesktopOpen;
  }

  setMobile(isMobile: boolean) {
    if (this._isMobile === isMobile) return;
    this._isMobile = isMobile;
    // Reset any in-flight gesture when the viewport class changes.
    this.dragOffset = null;

    if (isMobile) {
      this.isOpen = false;
    } else {
      this.isOpen = this.desktopOpen;
    }
  }

  /** A maximized call hides the drawer even in a narrow window. */
  private wideCall = $state(false);

  suspendDrawer() {
    this.wideCall = true;
    if (this.isMobile) this.close();
    return () => {
      this.wideCall = false;
    };
  }

  get drawerOpen() {
    return this.isMobile && this.isOpen && !this.wideCall;
  }

  toggle() {
    this.cancelDrag();
    if (this.isMobile && this.wideCall) return;
    if (this._isMobile) {
      this.isOpen = !this.isOpen;
      return;
    }

    this.setDesktopOpen(!this.isOpen);
  }

  get isMobile(): boolean {
    return this._isMobile;
  }

  /** Closed drawers remain mounted for their exit animation but must be inert. */
  get drawerClosed(): boolean {
    return this.isMobile && this.progress === 0 && this.dragOffset === null;
  }

  /**
   * Animation progress in [0, 1]. 1 = fully open, 0 = fully closed.
   * Uses `dragOffset` when present (live finger), otherwise mirrors `isOpen`.
   * Only meaningful on mobile; desktop should ignore this.
   */
  get progress(): number {
    if (this.dragOffset !== null) {
      const width = this.panelWidth;
      if (width <= 0) return this.isOpen ? 1 : 0;
      const base = this.dragBaselineOpen ? 0 : -width;
      const px = clamp(base + this.dragOffset, -width, 0);
      return 1 + px / width;
    }
    return this.isOpen ? 1 : 0;
  }

  close() {
    this.cancelDrag();
    this.isOpen = false;
    if (!this._isMobile) {
      this.setDesktopOpen(false);
    }
  }

  cancelDrag() {
    this.dragOffset = null;
  }

  startDrag() {
    if (!this.isMobile || this.wideCall) return;
    this.dragBaselineOpen = this.isOpen;
    this.dragOffset = 0;
  }

  updateDrag(deltaPx: number) {
    if (this.dragOffset === null) return;
    this.dragOffset = deltaPx;
  }

  /**
   * Commit a drag. Opens or closes based on final progress and fling velocity
   * (px/ms — positive = towards the inline end, opening). Always clears `dragOffset` so
   * CSS transitions resume.
   */
  endDrag(velocityPxPerMs: number) {
    if (this.dragOffset === null) return;
    const finalProgress = this.progress;
    const fling = Math.abs(this.dragOffset) >= 32;
    this.dragOffset = null;

    const VELOCITY_THRESHOLD = 0.5;
    if (fling && velocityPxPerMs > VELOCITY_THRESHOLD) {
      this.isOpen = true;
    } else if (fling && velocityPxPerMs < -VELOCITY_THRESHOLD) {
      this.isOpen = false;
    } else {
      this.isOpen = finalProgress >= 0.5;
    }
  }

  initViewportTracking(breakpoint = '(max-width: 767px)'): () => void {
    const mq = window.matchMedia(breakpoint);
    this.setMobile(mq.matches);

    const handler = (e: MediaQueryListEvent) => this.setMobile(e.matches);
    mq.addEventListener('change', handler);
    return () => mq.removeEventListener('change', handler);
  }

  private setDesktopOpen(open: boolean) {
    this.desktopOpen = open;
    this.isOpen = open;
  }
}

function clamp(v: number, min: number, max: number) {
  return Math.max(min, Math.min(max, v));
}

export const sidebarNav = new SidebarNavState();

// ---------------------------------------------------------------------------
// QuickSwitcher — Cmd+K palette visibility
// ---------------------------------------------------------------------------

/**
 * Controls visibility of the QuickSwitcher palette. The palette itself is
 * mounted once at the root layout level; this singleton lets any component
 * (header buttons, keyboard shortcuts, etc.) request that it open.
 */
class QuickSwitcherState {
  visible = $state(false);

  open() {
    this.visible = true;
  }

  close() {
    this.visible = false;
  }
}

export const quickSwitcher = new QuickSwitcherState();

// ---------------------------------------------------------------------------
// FullscreenVideo — video overlay state
// ---------------------------------------------------------------------------

/**
 * The inline VideoPlayer lives inside a virtua-virtualized list. Native
 * fullscreen (the browser Fullscreen API) would cause virtua to recalculate,
 * unmount the video DOM node, and immediately exit fullscreen. Instead, we
 * render a separate Vidstack player in a fixed overlay outside the list.
 *
 * The overlay requests native fullscreen and falls back to a full-window view.
 */
export type FullscreenVideoSource = {
  src: string;
  type: string;
};

type FullscreenVideoSourceRefresher = () => Promise<FullscreenVideoSource | null>;

let _source = $state<FullscreenVideoSource | null>(null);
let _fallbackSource = $state<FullscreenVideoSource | null>(null);
let _poster = $state<string | null>(null);
let _startTime = $state(0);
let _refreshSource: FullscreenVideoSourceRefresher | null = null;
let _recoveryPromise: Promise<boolean> | null = null;
let _generation = 0;

export const fullscreenVideo = {
  get isOpen() {
    return _source !== null;
  },
  get source() {
    return _source;
  },
  get poster() {
    return _poster;
  },
  get startTime() {
    return _startTime;
  },

  open(
    source: FullscreenVideoSource | string,
    poster: string | null,
    startTime: number,
    fallbackSource: FullscreenVideoSource | null = null,
    refreshSource: FullscreenVideoSourceRefresher | null = null
  ) {
    _generation++;
    _source = typeof source === 'string' ? { src: source, type: 'video/mp4' } : source;
    _fallbackSource = fallbackSource;
    _refreshSource = refreshSource;
    _recoveryPromise = null;
    _poster = poster;
    _startTime = startTime;
  },

  close() {
    _generation++;
    _source = null;
    _fallbackSource = null;
    _refreshSource = null;
    _recoveryPromise = null;
    _poster = null;
    _startTime = 0;
  },

  useFallback() {
    if (!_fallbackSource) return false;
    _source = _fallbackSource;
    _fallbackSource = null;
    return true;
  },

  recover(): Promise<boolean> {
    if (this.useFallback()) return Promise.resolve(true);
    if (!_refreshSource) return Promise.resolve(false);
    if (_recoveryPromise) return _recoveryPromise;

    const generation = _generation;
    const refreshSource = _refreshSource;
    _recoveryPromise = refreshSource()
      .then((source) => {
        if (!source || generation !== _generation || refreshSource !== _refreshSource) return false;
        _source = source;
        return true;
      })
      .finally(() => {
        if (generation === _generation) _recoveryPromise = null;
      });
    return _recoveryPromise;
  }
};
