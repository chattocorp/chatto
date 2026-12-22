/** Sidebar link write rules from cli/internal/core/room_groups.go and errors.go. */
export const MAX_SIDEBAR_LINK_LABEL_BYTES = 80;
export const MAX_SIDEBAR_LINK_URL_BYTES = 2048;

const utf8 = new TextEncoder();
const malformedEscape = /%(?![\da-f]{2})/i;

/** Match Go strings.TrimSpace, including U+0085 and excluding U+FEFF. */
export function trimSidebarLinkField(value: string): string {
  return value.replace(/^\p{White_Space}+|\p{White_Space}+$/gu, '');
}

/** Check the fields sent to CreateSidebarLink or UpdateSidebarLink after any host shorthand expansion. */
export function validateSidebarLink(rawLabel: string, rawURL: string) {
  const label = trimSidebarLinkField(rawLabel);
  const url = trimSidebarLinkField(rawURL);
  return {
    label,
    url,
    labelError: !label
      ? 'required'
      : utf8.encode(label).length > MAX_SIDEBAR_LINK_LABEL_BYTES
        ? 'tooLong'
        : undefined,
    urlError:
      utf8.encode(url).length > MAX_SIDEBAR_LINK_URL_BYTES
        ? 'tooLong'
        : !validTarget(url)
          ? 'invalid'
          : undefined
  } as const;
}

function validTarget(url: string): boolean {
  // Go parses a local request URI without splitting off a fragment. For
  // absolute URLs it parses the fragment separately. Both leave queries raw.
  const local = url.startsWith('/');
  const hash = local ? -1 : url.indexOf('#');
  if (hash >= 0 && malformedEscape.test(url.slice(hash))) return false;
  const uri = hash < 0 ? url : url.slice(0, hash);
  if (Array.from(uri).some((c) => c.charCodeAt(0) < 32 || c.charCodeAt(0) === 127)) return false;
  const [path = ''] = uri.split('?', 1);
  if (malformedEscape.test(path)) return false;
  if (local) return !url.startsWith('//') && !url.includes('\\');

  // A browser URL repairs missing slashes, converts backslashes, checks
  // port ranges and normalises hosts. Validate the original authority instead.
  const authority = /^https?:\/\/([^/]+)/i.exec(path)?.[1];
  if (!authority) return false;
  const at = authority.lastIndexOf('@');
  if (at >= 0 && /[^\w.:~!$&'()*+,;=%@-]/.test(authority.slice(0, at))) return false;
  const host = authority.slice(at + 1);
  if (host.startsWith('[')) return validIPv6Host(host);
  // net/url accepts non-ASCII host bytes and escapes for them or a percent sign.
  return (
    !!host && /^([\w.~!$&'()*+,;=\]<>"\x80-\uFFFF-]|%(?:25|[89a-f][\da-f]))*(?::\d*)?$/i.test(host)
  );
}

/** Check the IPv6 address separately because browser URLs do not support zone IDs. */
function validIPv6Host(host: string): boolean {
  const match = /^\[([\da-f:.]+)(?:%25([\s\S]+))?\](?::\d*)?$/i.exec(host);
  if (!match || !URL.canParse('http://[' + match[1] + ']')) return false;
  const zone = match[2];
  if (!zone) return true;
  if (zone.includes('[') || /%[89a-f]/i.test(zone)) return false;
  const decoded = zone.replace(/%([\da-f]{2})/gi, (_, hex: string) =>
    String.fromCharCode(parseInt(hex, 16))
  );
  return !zone.includes(' ') && !/[^\w.~!$&'()*+,;=:[\]<>" %\x80-\uFFFF-]/.test(decoded);
}
