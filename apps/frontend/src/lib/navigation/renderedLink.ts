/** Shared navigation for links supplied through Markdown and sidebar content. */
import { isPlainClick } from './isPlainClick';
import { goto } from '$app/navigation';
import { match } from '$app/paths';
import type { ResolvedPathname } from '$app/types';
import { resolveChatRoute } from '$lib/chatLinks';

/** Rewrite registered Chatto routes; keep other web destinations external. */
export function renderedLinkTarget(href: string) {
  const path = resolveChatRoute(href);
  return path
    ? { href: path }
    : { href, target: '_blank' as const, rel: 'noopener noreferrer' as const };
}

async function openLocalPath(path: ResolvedPathname): Promise<void> {
  try {
    await goto(path);
  } catch {
    // A link can target a newer Chatto route. Kit 3 rejects these links.
    // Only fall back for an unknown route, never for a cancelled navigation.
    if (!(await match(path))) window.location.assign(path);
  }
}

/** Open a content URL with the current catalogue, also for menu and composer actions. */
export function openRenderedLink(href: string, newWindow = false): void {
  const path = resolveChatRoute(href);
  if (path !== null && !newWindow) {
    void openLocalPath(path);
  } else {
    window.open(path ?? href, '_blank', 'noopener,noreferrer');
  }
}

/** Route plain Chatto clicks locally; leave external links and browser gestures native. */
export function handleRenderedLinkClick(event: MouseEvent, href: string): void {
  if (!isPlainClick(event)) return;
  const path = resolveChatRoute(href);
  if (path === null) return;
  event.preventDefault();
  void openLocalPath(path);
}
