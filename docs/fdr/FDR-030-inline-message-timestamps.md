# FDR-030: Inline Message Timestamps

**Status:** Active
**Last reviewed:** 2026-10-15

## Overview

Users can insert an absolute timestamp into a message so every reader sees the
same instant formatted for their own locale, timezone, and 12/24-hour
preference. This is for lightweight coordination in chat, not for scheduling
events or reminders.

## Behavior

- The bundled composer includes a timestamp picker with a date field, hour and
  minute selects, and an IANA timezone field. The hour labels use the viewer's
  12-hour or 24-hour clock setting, like rendered message times.
- Each time the picker opens, it shows the current browser time in the user's
  preferred timezone, or the browser timezone if no preference is set.
- Inserting a timestamp writes a stable text token into the message body:
  `<t:UNIX_SECONDS:F>`.
- Both composers show valid timestamp tokens as the same pill that rendered
  messages show, in the viewer's time settings. They use the link pill rules of
  [FDR-032](FDR-032-message-formatting.md): the caret moves over the pill as
  one unit, clicking the pill reveals the token for editing, Backspace after the pill or
  Delete before it removes the whole token, and the message keeps the token.
  Tokens in code, links, and quotes stay visible as source, because messages do
  not render them there.
- Rendered messages replace valid timestamp tokens with localized date-time
  text using the viewer's display preferences.
- In plain-text Web Push previews, the server formats valid timestamps in the
  recipient's saved time zone and shows the UTC offset for each timestamp. If
  the recipient has no saved time zone or the server cannot use it, the server
  uses UTC. The preview uses the recipient's 12-hour or 24-hour clock setting,
  with 24-hour time as the default. The server formats the timestamps before
  it truncates the preview. The browser can display the result without a
  service worker.
- Rendered timestamps include a small clock icon and are clickable. Clicking
  opens a compact details popover showing local time and a live-updating
  relative time.
- Invalid timestamp tokens stay visible as literal message text.
- In rendered messages and Web Push previews, timestamp tokens in inline
  code, code blocks, blockquotes, and links stay literal.
- Editing a message exposes and preserves the raw timestamp token.
- Older clients that do not understand timestamp tokens show the raw token.

## Design Decisions

### 1. Timestamp tokens are body text

**Decision:** Inline timestamps are stored as message-body text instead of new
protobuf fields or structured message spans.
**Why:** Message bodies are already mutable, encrypted content. A text token is
compatible with old clients and does not change persisted EVT payloads or public
ConnectRPC message shapes.
**Tradeoff:** Integrations that want native timestamp rendering must understand
the token syntax themselves.

### 2. V1 supports one exact format

**Decision:** V1 supports `<t:UNIX_SECONDS:F>` only, rendered as an exact
localized date and time.
**Why:** The immediate use case is removing manual timezone conversions from
announcements. Exact date-time rendering avoids ambiguity in old threads.
**Tradeoff:** Compact and relative timestamp styles can be added later, but are
not part of the first supported syntax.

### 3. The picker selects the time with selects

**Decision:** The picker uses a native date input, and an hour select and a
minute select for the time. It does not use a native `time` or
`datetime-local` input.
**Why:** Native time inputs always use the browser or operating-system clock.
A page cannot set them to 12-hour or 24-hour time
([whatwg/html#6698](https://github.com/whatwg/html/issues/6698)). Selects with
labels from the same formatter as message times follow the viewer's setting
with no custom control.
**Tradeoff:** The minute select has 60 options, and the time cannot be typed
as one value.

## Permissions

No dedicated permission. Anyone who can post or edit a message can include a
timestamp token in that message body.

## Related

- **ADRs:** ADR-011, ADR-043, ADR-065
- **FDRs:** FDR-004, FDR-006, FDR-013, FDR-022
