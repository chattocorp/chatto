import { match } from '$app/paths';
import { goto } from '$app/navigation';
import { isSafeInternalPath } from '$lib/navigation/safeInternalPath';

const RETURN_URL_KEY = 'returnUrl';
const RETURN_NAVIGATION_KEY = 'returnUrl:navigating';

function readSafePath(key: string): string | null {
  const value = sessionStorage.getItem(key);
  if (!value) return null;
  if (isSafeInternalPath(value)) return value;

  sessionStorage.removeItem(key);
  return null;
}

/** Store a safe app path to resume after authentication. */
export function saveReturnUrl(path: string): void {
  sessionStorage.removeItem(RETURN_NAVIGATION_KEY);
  if (isSafeInternalPath(path)) {
    sessionStorage.setItem(RETURN_URL_KEY, path);
  } else {
    sessionStorage.removeItem(RETURN_URL_KEY);
  }
}

/** Whether authentication return navigation is queued or already underway. */
export function hasPendingReturnNavigation(): boolean {
  return readSafePath(RETURN_NAVIGATION_KEY) !== null || readSafePath(RETURN_URL_KEY) !== null;
}

/** Whether an existing return navigation already owns routing. */
export function isReturnNavigationInProgress(): boolean {
  return readSafePath(RETURN_NAVIGATION_KEY) !== null;
}

/**
 * Take the queued return path so a route load can redirect to it.
 *
 * Returns null when no path is queued or a navigation already owns the path.
 */
export function takeReturnNavigationTarget(): string | null {
  if (isReturnNavigationInProgress()) return null;

  const returnUrl = readSafePath(RETURN_URL_KEY);
  if (!returnUrl) return null;
  sessionStorage.removeItem(RETURN_URL_KEY);
  return returnUrl;
}

/** Navigate to a safe frontend or backend path after authentication. */
export async function navigateAfterAuthentication(
  path: string,
  options?: { replace: boolean }
): Promise<void> {
  const target = isSafeInternalPath(path) ? path : '/';
  // Kit 3 rejects goto for backend paths. OAuth also needs a document load
  // for the consent route, even though it has a matching page.
  if (target.startsWith('/oauth/') || !(await match(target))) {
    if (options?.replace) window.location.replace(target);
    else window.location.href = target;
    return;
  }
  // eslint-disable-next-line svelte/no-navigation-without-resolve -- validated concrete URL, not a route pattern
  await goto(target, options);
}

/**
 * Claim and resume a stored return path exactly once.
 *
 * The in-progress marker prevents the authenticated chat landing route from
 * racing its default redirect against this navigation.
 */
export async function resumeReturnNavigation(): Promise<boolean> {
  if (isReturnNavigationInProgress()) return true;

  const returnUrl = takeReturnNavigationTarget();
  if (!returnUrl) return false;
  const currentUrl = window.location.pathname + window.location.search + window.location.hash;
  if (returnUrl === currentUrl) return true;
  if (returnUrl.startsWith('/oauth/')) {
    await navigateAfterAuthentication(returnUrl);
    return true;
  }

  sessionStorage.setItem(RETURN_NAVIGATION_KEY, returnUrl);
  try {
    await navigateAfterAuthentication(returnUrl);
  } catch {
    console.warn('Return URL navigation failed');
  } finally {
    if (sessionStorage.getItem(RETURN_NAVIGATION_KEY) === returnUrl) {
      sessionStorage.removeItem(RETURN_NAVIGATION_KEY);
    }
  }
  return true;
}
