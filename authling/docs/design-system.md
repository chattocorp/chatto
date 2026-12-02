# Authling design system

Authling uses templ, Tailwind CSS, and native HTML. Fonts and icons are served
from Authling's own origin. Locally bundled htmx enhances ordinary navigation;
templ still renders each page. This system applies to authentication, consent,
account, and admin pages.

## Foundations

The design is quiet and friendly: soft surfaces, few lines, and one accent
color. Use IBM Plex Sans for interface text. Use monospace only for identifiers
and verification codes. Use a small type scale:

| Size | Use |
| --- | --- |
| 24px semibold | The page heading (`h1.page-title`) |
| 18px semibold | Panel and section headings |
| 16px | Body text, inputs, and buttons |
| 14px | Field labels, hints, table headers, badges, and tabs on small screens |

Normal line height is 24px. Input text at 16px avoids focus zoom on mobile
browsers.

Use a 4px spacing grid. Forms have 16px between fields and 24px before the first
field. Related text has 4–8px between lines or groups. Buttons and inputs are at
least 44px high, including compact buttons. Control corners are 10px; card,
record, and table corners are 16px. Cards and panels use `--ui-raised`,
`--ui-raised-border`, and `--ui-raised-shadow` for separation from the canvas.
Inputs and nested records do not have elevation shadows. The page canvas is a
flat color. Cards have no title bars or footer bars: headings sit in the card
body, and a card footer is separated by a single line.

Shared colors live in `web/src/app.css`. Light and dark values are defined once;
components use semantic Tailwind names. Do not add per-page neutral shades.
Both modes use neutral gray surfaces and an indigo accent for primary actions,
focus, and the brand mark. Dark mode uses near-black surfaces and soft gray text.
Secondary and destructive buttons use tinted fills, not outlines.

| Token | Use |
| --- | --- |
| `canvas` | Page background |
| `surface` | Input and record background |
| `raised` | Cards, panels, and toasts |
| `subtle`, `subtle-strong` | Secondary buttons and their hover, badges, records, and the tab track |
| `ink`, `muted` | Primary and secondary text |
| `line`, `control-line` | Content separators and control boundaries |
| `action`, `action-hover`, `on-action` | Primary actions and their text |
| `accent-text` | Accent-colored link text, such as Create account |
| `focus` | Keyboard outlines and input rings |
| `danger`, `success`, `warning` | Status text, paired with matching `*-surface` |

Color is supplementary. Notices explain results in words. Errors and warnings
use alert semantics; success and neutral feedback use status semantics. Disabled
controls remain native disabled controls. Do not remove keyboard focus outlines
from controls. Elements that only scripts and skip links can focus, such as
`<main>` with `tabindex="-1"`, are reading positions, not controls. They do not
show a focus outline.

## Layouts and components

Sign-in and registration use a `focus-card` with a 28rem maximum width. These
forms are the most important surface, so they adapt to the screen:

- The form always sits in a raised card.
- Below 40rem, the card has 24px padding and fills the width inside a 16px
  gutter. From 36rem tall, it is centered vertically between the header and
  the footer.
- Below 36rem tall, such as a phone in landscape, the card has 20px padding.
- Below 44rem tall, spacing is compact and the page heading is 20px, so the
  sign-in form fits a small laptop window or a 500 × 445px sign-in popup
  without scrolling. A phone in
  landscape shows the primary action without scrolling.
- Sign-in has no footer section. "Forgot your password?" and "Create account"
  share one row of quiet 44px buttons below the Sign in button.
- From 40rem wide and 36rem tall, the card has 40px padding. `focus-main` centers the card
  horizontally and vertically in the whole window: the site header row is
  60px high, and the same space below the card balances it. On short
  screens, auto margins collapse and the document scrolls; the card's top stays
  accessible.

Every page except consent ends with a site footer: a 60px row, like the
header row, with the copyright line and legal links. It is hardcoded for
chatto.id for now. In a small sign-in popup, the form keeps priority and the
footer follows below it. Consent opens in small popups that must not scroll,
so it has no footer.

Account, recovery, and administration pages use a 64rem content container.
The site header aligns with this container. It shows the signed-in account on
every page: its picture or a generic icon, and its email address. This is
plain text, not a link: the site name and logo lead to the account page. On
narrow screens, only the picture shows. For
administrators, it also shows Administration navigation on every page except
consent. Pages do not pass the signed-in account to the layout: the layout
reads it once per request with `currentViewer`.
The account page (`/account`) has no visible page heading and no section
navigation. An `sr-only` h1 keeps "Your account" for assistive technology. The
page shows the Profile, Connected apps, Sign out, and Delete account
panels in this order. Connected apps shows only when the account has at least
one authorized app; there is no empty state. Account tasks use full-width panels. Fields and
explanatory text have a narrower maximum width for readability.
Each functional section
uses a `panel` that fills the container width. The user directory keeps its
heading, table, and pagination in one panel. Panels use the same surface and
border tokens as focused cards, and the panels of one section are separate cards
with 16px between them. Titles and descriptions sit in the padded content body.
Single-card pages, such as sign-in, center their heading.
Sessions and connected apps remain records inside
their panels. Consent keeps its narrow, compact layout for authorization popups.

Use `ui.Heading` once per page and `ui.SectionHeading` for account task panels.
Use `settings-heading` and `settings-description`
for sections, and `form-stack` for normal forms. Consent may use a compact action
row. Allow scrolling for long content, expanded disclosures, or increased text
size; never hide overflow to make a page fit.

The [component guide](../internal/web/ui/README.md) describes the templ API.
Page templates live beside their feature handlers in `internal/web/`.
`layout.templ` owns the document and page shell. Keep feature content in its
own template and shared markup in `ui/`.
Use components when markup carries shared semantics: labels and hints, notices,
or table captions. Use CSS primitives for native buttons, links, and disclosures.
A wrapper around every HTML element is not required.

Buttons use `button` plus `button-primary`, `button-secondary`, or `button-danger`.
Add `button-compact` for record actions and `w-full` where the layout needs it.
Use links for navigation and buttons for actions. Set button types explicitly.
Use `text-link` for inline navigation.

Use `ui.Field` for text, email, and password inputs. Supply native validation,
autocomplete, and required attributes at the call site. Never return passwords
as input values. Put hints in the hint argument to connect `aria-describedby`.
Use `aria-invalid` only when the server knows which field is invalid; login
failures must not disclose whether an address exists. `ui.CodeField` keeps one
native input behind six decorative cells.

Use native `details` with `disclosure` for optional information, or `table-details`
for small table identifiers. Tables retain native row and column headers; only
the table region scrolls horizontally on narrow screens.

## Preview and verification

The HTML head includes a small light/dark canvas style before external assets.
Its exact CSP hash permits this style without permitting arbitrary inline CSS.
Keep its fallback colors in `internal/web/assets.go` aligned with the canvas tokens.

Ordinary links use htmx to replace the body while keeping the document alive.
Ordinary sign-in and profile editing also use htmx, including validation errors
and account redirects. Their submit buttons are disabled while a request is
pending. A failed network request preserves input and displays a message; it
does not automatically repeat the submission.
OAuth sign-in, other forms, consent pages, and authentication links with
query parameters keep native navigation. Titles, browser history, and keyboard
focus follow the destination.
History pages are fetched again instead of stored in htmx's browser cache.
Without JavaScript, all links and forms use ordinary browser navigation.
Page changes have no animation. htmx swaps content directly; CSS View
Transitions are not used.
The initial canvas style remains active without the external stylesheet.

Start the development Authling server and open `/dev/ui`. The preview is
registered only in binaries built with the `bootstrap` tag. Static examples read
no account data and have no save actions. Production binaries return 404 for this
path. The page follows the browser's light/dark preference.

Use `ui.Toast` for completed actions and ordinary result feedback. JavaScript
moves these notices into a fixed stack with dismiss buttons and polite live
announcements. Each toast expires after eight seconds; hover, keyboard focus,
and a hidden browser tab pause its timer. Navigation clears the old stack.
Consumed result flags are removed from the URL to prevent repeat notifications
on reload. Without JavaScript, feedback remains visible inline. Use `ui.Notice`
for form errors and security warnings that must remain beside their context.

Inspect normal, invalid, disabled, read-only, and pending states. Check keyboard
focus, empty tables, long content, first/last-page navigation, and narrow layouts.
Then check real pages. Test forms without
JavaScript and retain native validation and autofill. Check long names and email
addresses. Standard consent must fit at 520 × 500px; forms must remain usable at
320px width. Arbitrary long content and zoomed text may need scrolling.

Run `mise codegen-templates`, `mise build-web`, and `mise test-e2e` from
`authling/`. Check both build modes with `mise test` when the preview route changes.
