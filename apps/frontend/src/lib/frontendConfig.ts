/** Settings supplied by the serving Chatto server or standalone frontend image. */
import { canonicalServerOrigin } from '$lib/serverUrl';

/** Meta element name that `cli/internal/http_server/frontend_config.go` writes. */
const GUTTER_META_NAME = 'chatto-gutter';

/**
 * Whether this frontend shows the Server Gutter and the Server Directory, so
 * users can add and switch between servers. A Chatto server that serves the
 * bundled frontend sets this from `frontend.gutter.enabled`, which is off by
 * default. Without the meta element, for example in the standalone frontend
 * and the desktop app, the gutter stays on.
 */
export function readGutterEnabled(doc: Document | undefined): boolean {
  const meta = doc?.querySelector<HTMLMetaElement>(`meta[name="${GUTTER_META_NAME}"]`);
  return meta?.content !== 'false';
}

/** The standalone image supplies an ordered list of HTTPS origins. */
export function readServerConfig(doc: Document | undefined) {
  const list = doc?.querySelector<HTMLMetaElement>('meta[name="chatto-servers"]')?.content;
  const origins = new Map<string, string>();
  for (const entry of list?.split(',') ?? []) {
    const origin = canonicalServerOrigin(entry);
    if (!origin?.startsWith('https://')) continue;
    // Server routes identify registrations by hostname alone.
    const hostname = new URL(origin).hostname;
    if (!origins.has(hostname)) origins.set(hostname, origin);
  }
  const lock = doc?.querySelector<HTMLMetaElement>('meta[name="chatto-servers-locked"]');
  // A locked directory needs a valid landing server.
  return { origins: [...origins.values()], locked: origins.size > 0 && lock?.content === 'true' };
}

/** Settings stay fixed for the lifetime of the page. */
export const gutterEnabled = readGutterEnabled(globalThis.document);
export const serverConfig = readServerConfig(globalThis.document);
