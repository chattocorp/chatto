# Chatto Frontend Design System

This guide is the canonical entry point for implementing visible UI in the
Chatto frontend. Storybook is the visual catalog; this document explains how
to choose and extend its primitives.

Run `mise storybook` from the repository root to browse the catalog.

## Working Order

Before changing visible UI:

1. Inspect the relevant Storybook category and the nearest equivalent product
   surface.
2. Prefer an established Svelte component.
3. If no component fits, prefer a semantic utility from the
   [design-system stylesheets](#stylesheets).
4. Use raw Tailwind utilities for local layout and responsive composition.
5. Add or extend a primitive when the same visual or interaction recipe would
   otherwise be repeated.
6. Verify every applicable state: light and dark theme, narrow and wide layout,
   hover, focus-visible, pressed, disabled, loading, empty, and error.
7. Update the reusable component's Storybook story when its API or appearance
   changes.

This order is a decision aid, not a ban on native elements. Specialized chat,
media, menu, and toolbar controls often need native buttons combined with a
semantic utility because their behavior is not a committed form action.

## Styling and accessibility

- Use Tailwind 4 utilities and established components; avoid one-off CSS.
- Keep `src/app.css` scoped to Tailwind's `source('./')` detection root. Production
  CSS must not scan frontend E2E tests, scripts, or build configuration outside
  `src`; co-located unit tests and stories remain inside the application boundary.
- Use Iconify's dynamic utilities, for example `icon-[uil--check]`. Keep its Tailwind
  plugin in dynamic mode; configuring `prefixes` eagerly expands complete icon
  collections and materially increases production-build memory.
- Follow [Inset Frame](#inset-frame) and
  [Preview surfaces](#preview-surfaces) for menus and media.
  Keep the matching Storybook comparisons current.
- Use base text for content and smaller text for metadata. Use existing
  color tokens. Tailwind silently drops unknown utilities such as `bg-elevated`.
  Avoid decorative edge stripes. Give controls a pointer cursor.
- Hide decorative Iconify spans with `aria-hidden="true"`. An icon that alone
  carries meaning needs `role="img"` and an `aria-label`; a `title` alone is not
  an accessible name.
- Give toggle buttons a stable accessible name and express their state with
  `aria-pressed`, rather than switching the label between two actions.
- Every `svelte-ignore a11y_*` comment needs a separate comment directly above
  it that states why the element stays accessible.
- Render loading, empty, and error states inside the panel or list area that
  they replace, with `LoadingDots`, `EmptyState`, and `Hint`. Do not leave a
  blank area while the first page loads. Use `LoadingFog` only for pending
  images, video, and other media.
- Do not use `{@html}` directly in feature components. Render trusted markdown
  HTML through `$lib/ui/MarkdownHtml.svelte`, which is the reviewed exception.
- Use `<SkeletonImg>` instead of `<img class="skeleton">`.
- Use `link` for inline links, not a hand-built `text-action` treatment.

## Selectable Record Collections

Selectable or directly actionable records use the same inset-box treatment as
message search results:

- Use `selectable-list` on non-table collections and `selectable-list-item` on
  each navigable, draggable, or directly actionable record.
- Use `ActivityListRow` for newest-first activity records that have one primary
  open action and optional row actions. It owns the important fill, pending
  state, and hover-reveal action shell. Put `ActivityAvatar` in its `leading`
  snippet. Notifications and Threads share `ActivityRowText`: a single-line
  title, responsive location column, and timestamp. It shows unread activity
  in bold and read activity in muted text, with subdued metadata.
  Use small avatars and the row's `compact` and `overlayActions`
  options; touch inputs keep a separate visible action.
  Set the text body's `overlayActions` to the number of overlaid actions.
  Its optional `location` snippet adds a truncated column before the time.
  Put `@container/activity` on the row; this column hides below 36rem, matching
  the notification room column. Location and time use `text-subdued`.
  Notification summaries always stay on one line and truncate when needed.
  Below 36rem, the row shows only the title. The timestamp stays available to
  screen readers.
  The time remains available to screen readers.
  Cross-server notifications show the server logo with its name in a tooltip
  and visually hidden text, without a repeated server-name line.
  Both feeds use `ActivityDaySection` and `groupByActivityDay` for calendar-day
  headings. The section supplies a row-time formatter: relative time for Today,
  local clock time for older days. Pass the same timestamp for grouping and
  row formatting, including when a feed changes sort order.
- Rows rest transparently on the owning `background` work plane. Threads
  uses an avatar dot for unread rows, so bold text is not the only unread cue.
  Notification and thread rows use neutral backgrounds for all attention levels. Hover and keyboard
  focus rise exactly one level to `surface`; do not introduce ruled
  separators or a stronger surface jump.
- Each row owns its rounded shape. The collection owns only the standard
  `p-1` inset and `gap-1`, so selections never merge into a single slab.

## Sidebar Navigation

### User identity cards

Use `UserCard` for member entries, the current-user card, and call participant
headers. It owns identity alignment, name truncation, secondary text, and
action placement. All variants use a 3 rem identity row, the same padding, and
a semibold display name. Pass `username` to show the isolated `@username`
below the name. Use `row` for a shell surface only on hover or keyboard focus,
`card` for a permanent shell surface, and `plain` inside an existing card.
Call cards use the same shell surface without an extra border. Supply avatar,
badge, indicator, action, and optional body snippets. Avatar snippets normally use `UserAvatar`
at size `sm`.

Cards with a `menu` open it when the identity is clicked and use a pointer cursor.
Pass `identityAttributes` to override the identity button. Put independent controls in
the `actions` snippet so buttons never nest. Pass `menu` with a label, click
callback, and expanded state for the standard three-dot button. Member entries
use this button as well as the clickable identity. Use `menu.revealOnHover` to
hide the button until hover or keyboard focus; touch devices keep it visible.
Use `menu.oncontextmenu` for right-click access from the whole card.
Icon actions in the `actions` snippet use `CompactActionButton`, the same format
as the three-dot button. A persistent mode toggle, such as privileged mode, uses
`user-card-toggle` instead: a 36 px square with a large, muted icon and no fill
at rest. Add `user-card-toggle-active` while the mode is on. It gives the toggle
a warning-tinted raised fill and a warning icon, so the elevated mode stays
visible at a glance. Change the icon with the state, for example from a shield
to a shield with a check mark.
The identity row cannot shrink below the shared control height. For the current-user card, omit
the identity button and supply the presence button in `avatar`. Callers own
profile menus, presence lookup, permissions, audio-level sources, and media
lifecycles; the shared component does not read application stores.

Pass `voiceLevel` as a getter returning a normalized 0–1 microphone level to
show voice activity. The internal `VoiceActivity` canvas stays behind the
identity row, so video and screen shares remain clear. Distorted two-dimensional
simplex noise forms three translucent layers of broad fog wisps. Each layer has
its own scale, seed, and drift direction; source-over composition lets them
overlap without becoming an opaque fill.
The renderer enlarges a bounded alpha texture and tints it with the accent colour.
Microphone volume controls opacity and spread, with a quick rise and a gentle
fade. Smoothed volume also controls travel speed: quiet speech drifts and louder
speech moves faster, without position jumps when the level changes. The fog
disappears in silence. Reduced motion fixes the texture
and updates intensity without animation. All layers share a sampling clock and an
animation loop; silent and offscreen cards do not request animation frames.
Do not add a separate speaking border or pulse to the card.

### Sidebar links

Below the `md` breakpoint, the drawer leaves a 3rem strip of the client visible
at the inline end. The existing dark backdrop covers this strip; tap it to
close the drawer. The server gutter keeps its width and the navigation pane
fills the remaining space. Both panes inherit one animation state through `sidebar-drawer`.
Mouse drawers use the thread overlay's 300 px slide and fade. Touch drawers
move the full frame width to follow a finger. Select a destination, use the app-header toggle, or swipe towards
the inline start to close the drawer. Desktop sidebar sizing is unchanged.

Sidebar links use `sidebar-item`. Set `aria-current="page"` on the current
route. Rows keep compact spacing for both mouse and touch input.
Text and icon sizes do not change. Keep long
navigation lists in a scrollable region so all rows remain reachable.
The shared primitive uses a quiet action-coloured fill and an
action-coloured icon. Current links and selected menu rows use flat fills,
without gradients, bevels, or shadows. A selected pane-header icon button
uses the same flat action fill and action-coloured icon. It marks the panel
that the button shows. On/off settings change the icon and label; they do not
use a fill. Apply `sidebar-item-attention`
only to unread content that is not the current route. Unread dots remain neutral. Notification badges
keep their semantic priority colour.

When one route path contains another navigation path, set `aria-current` only
on the most-specific matching item.

The server gutter has a distinct rule. The current server uses a two-pixel
text-coloured ring and a `surface-selected` surround. Keep the server artwork unchanged. Selection
stays separate from the accent-coloured keyboard focus outline. Do not add
a side stripe or cast shadow for navigation selection.

The 48 px server frame has a corner radius 2 px larger than the 44 px logo's
`rounded-xl` radius. This keeps the frame and artwork corners concentric.

### Sortable rows

Use `SortableRow` when users change the order of a list, for example the rooms
and links of a room group or the groups of a server. Put it in
`Panel noPadding`. The component renders the complete list. Do not use it for a
list with a fixed order that only navigates. Without `move`, it shows the same
rows without handles, for example for archived rooms.

- The drag handle has its own column and is always visible. A drag starts only
  on the handle, so a swipe elsewhere scrolls the page.
- Each row menu has **Move up** and **Move down**. Add other commands with the
  `commands` snippet. Rows do not move between lists by drag. Use a menu
  command and a dialog.
- On the handle, Space or Enter picks up the row and the up and down arrows move
  it. Space or Enter drops the row and Escape cancels.
- Only an explicit drop saves. For the keyboard, this is Space or Enter. Arrow
  steps change the local order only. Escape, a pointer press during a keyboard
  drag, the removal of the row, or the removal of the list during a drag must
  not save.
- Accepted drops continue to save after the list is removed, for example after
  navigation in the same server. Supply `canSave` to check the original server
  scope and permission before each request. When it returns `false`, for example
  after a change to a different server, the component drops the moves that wait.
  Bind `move` and `canSave` to the original list, not to the current route.
- If the user can open the same list again while drops still save, supply
  `onqueue`. It receives one promise for each queue. The promise also covers
  drops that the user adds before the queue is empty. Keep it outside the page
  and show `LoadingDots` in place of the reopened list until it resolves. Do not
  block the list that started the queue.
- `move` receives the item and the next visible row, or no row at the end. Save
  a relative move, so rows that the viewer cannot see keep their place. Resolve
  it after the server order is current. Reject it after a failure: the
  component then drops the moves that wait.
- The component announces each move and keeps focus on the moved row. Supply
  `fallback` to focus a control outside the list when no row remains. Call
  `focusHandle(id)` to focus a row that returns to the list, for example after
  **Unarchive**.

## Choosing A Primitive

| Need                                        | Use                                                                             | Avoid                                                        |
| ------------------------------------------- | ------------------------------------------------------------------------------- | ------------------------------------------------------------ |
| Committed text action or button-like link   | `Button` from `$lib/ui/form`                                                    | Rebuilding `btn-*` recipes in feature code                   |
| Form field                                  | `TextInput`, `TextArea`, `Select`, `Combobox`, `Checkbox`, or `RangeField`      | Raw controls unless the interaction is genuinely specialized |
| Short, visible settings choice list         | `ChoiceRow` inside a `radiogroup`                                               | Repeating indicator and selected-state markup                |
| Compact choice from a long or variable list | `Select`                                                                        | Expanding every device or option into a separate row         |
| Compact one-of-many mode                    | `SegmentedControl`                                                              | Separate buttons or independently styled chips               |
| Sections of one resource page               | `TabNav` in the `tabs` snippet of `PaneHeader`, with one route for each section | `SegmentedControl` or buttons that switch content in place   |
| Search and filters above a list or table    | `list-toolbar`                                                                  | A separate search panel                                      |
| Selectable non-table collection             | `selectable-list` and `selectable-list-item`                                    | Feature-local hover recipes                                  |
| List whose order users change               | `SortableRow`                                                                   | A second drag, keyboard or move-menu implementation          |
| Newest-first activity record                | `ActivityListRow` inside `selectable-list`                                      | Repeating row, unread, pending, and action-shell recipes     |
| Modal form                                  | `FormDialog`                                                                    | A dialog containing an unrelated hand-rolled form footer     |
| Confirmation                                | `ConfirmDialog`                                                                 | A custom destructive modal                                   |
| General dialog                              | `Dialog`; `BottomSheet` for touch-specific presentation                         | Fixed-position modal shells                                  |
| Floating menu or tooltip                    | `ContextMenu`, `HelpTooltip`, or `FloatingPopover`                              | Hand-written fixed positioning and z-index                   |
| Context-menu command                        | `MenuItem` inside `MenuSection`                                                 | `sidebar-item` or repeated icon and state markup             |
| Read-only labels and values                 | `DetailList` with `DetailItem`                                                  | A hand-built `dl` grid with local gaps and text sizes        |
| Static fact with an icon, beside commands   | `InfoRow` inside `info-row-list`                                                | Hand-built icon rows or local spacing beside menu entries    |
| Standard pane page                          | `PageTitle`, `PaneHeader`, `PaneContent`, and titled `Panel` sections           | Hand-rolled page widths, scrolling, and section cards        |
| Pane title and toolbar                      | `PaneHeader` with `IconButton size="header"` actions                            | Textual primary actions in the pane header                   |
| Named panel toggles in a pane header        | `pane-header-label-button`; show the label with a `pane-header` query           | Labels that push the title out of a narrow header            |
| Quiet icon-only action                      | `IconButton`; `tone="danger"` for a destructive action                          | A raw button with `icon-action` or local hover colours       |
| Icon-only committed action                  | `Button size="icon"` with `label`                                               | `btn-*` recipes on a raw square button                       |
| Mini icon action directly beside a value    | `mini-icon-action`                                                              | Adding padding, a background fill, or press scaling          |
| Icon action inside a text field             | `TextInput` `leading` or `trailing` snippet with `IconButton size="sm"`         | A borderless input inside a hand-built frame                 |
| Global app-header icon                      | `app-header-icon`                                                               | `IconButton` with compensating margins                       |
| Durable content container                   | `Panel` or `panel-shell`                                                        | Ad hoc card borders, radius, and elevation                   |
| Compact nested row                          | `surface-box`                                                                   | A panel nested inside another panel                          |

| Title outside a pane header or `Panel` | `title-hero`, `title-page`, or `title-section` | Repeating text size and weight recipes |
| Name for a group of items | `section-label` with a text colour | Repeating `text-xs` uppercase recipes |
| Status or scope label | `Pill` | One-off colored badges |
| Inline contextual notice | `Hint` | A panel used as an alert |
| Short note below a form or action | `Hint` with `plain` | A boxed `Hint` or hand-styled muted paragraph |
| Transient feedback | `toast` | Persistent inline copy that disappears automatically |
| Empty collection or search result | `EmptyState` | Bespoke centered placeholder markup |
| Text that matches a search | `search-match` through `SearchMatch` | A coloured background, bold text or a changed text colour |
| Loading content | `LoadingDots` sized to the content area | Rows shaped like future content; `LoadingFog` on non-media |
| Loading conversation timeline | `LoadingDots` at the bottom of the timeline | A fixed-height placeholder block |
| Loading image | A stable image frame with `LoadingFog` until load, then the existing fallback on error | An image with no reserved size |
| Part or its data failed to load | `LoadRetry` in place of the part | A hand-built message and Retry button |

`LoadRetry` also retries without the user while the tab is visible. Set
`autoRetry` to false when another attempt cannot repair the failure, such as
a server error that is not a network error.

`TextInput` and `Select` accept `labelHidden` when the surrounding context
already names the control, for example a policy column in a table row. The
label stays available to assistive technology. `TextInput` also supports the
`datetime-local` type for date and time entry.

`Select` uses a native control and plain-text options. The shared
`select-control` utility styles the picker where `appearance: base-select`
is supported. Other browsers keep their platform picker. Long menus scroll
and long option labels wrap within the viewport. The closed control uses
`control-raised`; the picker uses `floating-frame`. Both follow the depth
preference. Option rows keep flat selection and hover fills. Use `bind:value` for local
form values. Use `value` with `onValueChange` when the caller must apply a
change before it becomes the committed selection. The callback owns error
feedback; the control blocks further changes while pending and restores the
caller's value after completion or failure.

`Checkbox` and `ChoiceRow` use the same option-row shape and selected fill.
Use the square check indicator for an independent boolean setting. Use the
circular radio indicator for one choice in a group. Rows use a faint raised
edge. Empty indicators look inset; selected indicators use a reduced lighting
strength with no outer shadow. Disabled controls have no raised finish. Row and indicator colour transitions
use the shared `feedback-quick` utility: instant feedback in both
directions. Sidebar links and menu rows use the same timing. Keep transition
properties on the control; use the motion tokens below to tune feedback speed.

The quick finder uses `command-palette`, which composes the shared menu frame.
It keeps a compact search field and aligned result rows through
`command-palette-result`. The active result uses a flat neutral fill and a quiet
Enter cue. `keycap` supplies the shared keyboard-hint shape.
Quick switcher and keyboard-shortcut help share `PaletteFrame`. Below 768 px,
`palette-dialog` fills the visible content area below the app header, with safe-area padding and a
`PaneHeader` back arrow. Search stays available while the results scroll.
Use the flat `bg-background` pane surface and normal text size on narrow
screens, with header and search dividers. Do not retain the floating menu's
raised surround or recessed section boxes in this layout.
Keep the app header visible and undimmed, including while palette search
opens the software keyboard.
Narrow palettes are nonmodal. A header click dismisses the palette and runs
the selected header action on the first click. Desktop palettes remain modal.
Wider windows keep the compact floating frame. Layout changes retain the
same input, query, and focus. `modalViewport` keeps top-layer content above
the software keyboard; it is shared with task dialogs and bottom sheets.

Palette results that the user selects from the search field form a listbox:

- Set `listboxId` and `activeOptionId` on `PaletteSearch`. The input is then a
  combobox and names the active option.
- Give the results `role="listbox"` and a name. Keep the listbox in the DOM
  while the input is mounted, also without results.
- Let the listbox scroll, not the section around it. Set `tabindex="-1"` on
  the listbox, so that a scrollable list is not a Tab stop.
- Give each result `role="option"`, a stable ID, `aria-selected` and
  `tabindex="-1"`.
- Prevent the default action of `mousedown` on the listbox. Focus then stays in
  the input, also after a press on a heading or between results.
- Put the results below a `command-palette-heading` in a `role="group"` that
  the heading names.
- Keep the loading and empty content outside the listbox. Announce the number
  of results or the empty text in a `role="status"` after typing stops.

A palette without selectable results, such as shortcut help, does not set
these properties.

### Titles

`PaneHeader` and `Panel` style their own titles. For a title in other content,
use one of these utilities. Each sets the size, weight, colour and line wrapping:

- `title-hero`: the opening title of a welcome page, such as first run, server
  setup and the help overview.
- `title-page`: the name of the thing that a page or panel shows, such as a
  role, a member or a room invitation. Help articles use it for main sections.
- `title-section`: the title of a dialog or an authentication form, or of a
  group of cards on an overview page.

Keep the heading level correct for the document structure. The utility sets only
the appearance. Server names keep their own bold style because they are part of
the server's identity.

### Section Labels

`section-label` is the small uppercase label for a group of items. The room
groups in the sidebar and the sections of the server Overview use it, so the
same group reads the same in both places. It sets no colour; use `text-muted`
for a resting label.

## Attachment Description Icons

Never use a wheelchair icon for alt text or attachment descriptions. These
controls describe content; a wheelchair symbol does not communicate that action.
Use `icon-[uil--file-edit-alt]` for add and edit description actions in both the
composer and sent messages. Keep the translated action label in `aria-label`
and the tooltip, and hide the decorative icon from assistive technology.

## Joined Action Pills

Use `PillButtonGroup` for related independent actions in one shell. Each native
button uses `pill-button`. `pill-button-live` gives media that is on, such as a
camera or a screen share, a green glyph without a fill. A destructive action, such as Leave,
uses `pill-button` with a `text-danger` glyph. Unlike `SegmentedControl`, this group does not represent
one choice. Buttons retain independent labels, disabled states, and keyboard focus.

The group owns the rounded corners. Each segment uses the same `shell-lighting`
as the composer and user card, without a second lighting layer on the group. Flat mode
uses separators; 3D adds narrow gaps, softly rounded segment corners, and faint
individual highlights. These changes follow the animated depth preference.
Do not add `btn` or local bevels to its segments. The default height is
48 px, aligned with the composer and user card. Use `compact` for a 28 px
secondary row with 15 px icons and a smaller corner radius, such as the
composer formatting bar. Use `gaps={false}` for a continuous surface with separators and square inner
corners in every depth mode. The composer and user-card control rows use a 4 px gap above their main surface.
The composer uses this variant for three groups: inline text styles, block
formats, and lists with indentation. Only the groups have gaps between them. Formatting buttons use `aria-pressed` for the
shared active fill. Keep an intrinsic-width group inside a horizontal scroller
when the controls must stay on one row in a narrow pane.

Reply and edit indicators sit above the formatting toolbar and the input
surface, directly on the room work plane, without a fill. The composer grows
upwards when they appear, so the input does not move.

Below 400 px of composer content width, the editor uses the full inner width.
The formatting toggle sits below it at the start of the surface. Attachment,
timestamp, thread options, and Send stay together at the end. Groups wrap in very narrow
panes. Wider composers keep inline actions, with button labels from 560 px.
Layout and labels use the named
`composer` container.

In wider panes, a draft that grows beyond one text line also moves the actions
below the editor. Keep this layout until the draft is cleared or sent, or its
destination or edit mode changes. The extra text width can remove a line wrap;
keeping the expanded layout prevents repeated layout changes while typing.

Both composer toolbars use 44 px targets and 20 px icons in comfortable
density. Compact density uses 28 px controls and 15 px icons. Standalone composer actions use
`CompactActionButton` with `touchFriendly`; joined formatting groups use
`pill-button-group-touch`.
The formatting shelf scrolls horizontally when its controls do not fit.
In a wide, single-line composer, centre the editor and comfortable controls vertically.
The compact desktop controls retain their bottom offset; do not apply that offset
to the taller touch controls.

## Standard Dialogs

Use the standard dialog family for focused tasks:

- Use `ConfirmDialog` when a user must confirm one command.
- Use `FormDialog` when a dialog collects input and submits one form.
- Use `Dialog` for information, custom content, or two or more action paths.

All three components own responsive presentation. Below 768 px, task
dialogs become full-width bottom sheets only when a coarse pointer is available.
Mouse windows retain centred dialogs that fit the viewport. Sheets have a drag handle, `rounded-lg` top
corners, and safe-area spacing. Both layouts keep a `surface` frame around one
inset `background` work plane. `sheet-frame` owns the same 16 px side and bottom
surround for task dialogs and context-menu sheets, including safe-area spacing.
Do not add another outer inset in either component. Task work planes use 12 px
inner padding; desktop retains its existing frame. Feature components must not
select a mobile layout or render separate mobile content.

The header and actions stay visible while long body content scrolls. When a
short viewport or enlarged text leaves too little space, the sheet content
can scroll to keep every control reachable. Sheets follow the visual viewport
when a keyboard opens. Only the handle captures drag gestures. The body keeps
native scrolling. Resizing keeps the dialog, body, and action controls mounted.
Do not add a `Panel`, another work plane, or a footer divider inside this structure.

Dialog trays and floating menu shells use `floating-frame` for a faint top
highlight and lower shading across their padded frame. Content surfaces keep
their solid `background` fill and use `floating-inset` for a soft inner shadow
that makes them look recessed. Menu sections receive this shadow inside their
shared frame, including bottom sheets. The finish adds no backdrop blur or animation and retains
the existing outer shadow. Full-screen mobile media dialogs have no exposed
frame and do not use this finish. Standard panels share the frame highlight
and recessed content treatment. Panel title bands stay transparent so the
frame gradient continues around the content without a seam. The shared
`--frame-*` tokens reduce lower-edge shading and inset shadows in light mode;
dark mode retains the stronger depth treatment. Form input fields
keep their existing finish.

Declare task buttons in `Dialog` snippets: `primaryAction` for the main action,
`secondaryActions` for alternatives, and `dismissAction` for Cancel or Close.
Each snippet contains ordinary buttons; callers do not set responsive classes.
`FormDialog` supplies submit and Cancel. `ConfirmDialog` inherits this behavior.

Mobile actions fill the sheet width, have a minimum 48 px height, and wrap
complete labels, including loading labels. The order is primary, alternatives,
then dismissal. Desktop actions form an end-aligned row in the order dismissal,
alternatives, then primary. DOM and keyboard order follow the visible order.
Desktop labels can expand the dialog beyond its baseline width and truncate
only at the viewport limit on wide screens. Below 768 px, centred dialogs wrap
actions and complete labels to keep them readable. Keep alternative actions in
their intended order.

Use `secondary` for Cancel, `action` for the recommended path, and a semantic
tone such as `danger` only when the action has that meaning. Use an
action-specific icon on the committing action. Do not add an icon to Cancel
by default. The primary slot does not enable Enter activation: use a native
submit button or `Button`'s `defaultAction` where appropriate. Reserve `footer`
and `footerDetails` for specialized viewer controls. The prop types prevent
combining a custom footer with semantic actions. `footerDetails` requires `footer`.

Use the `sm` baseline size for short confirmations, `md` for ordinary custom
dialogs, and `lg` for dense content such as screen selection. Footer actions
can make each size wider on desktop. Keep the desktop viewport gutter. Do not add a
feature-specific width to a task dialog. Use `xl` only for a media viewer or a
browsing grid that grows with its content, such as the server directory in the
Add Server dialog.

The attachment image viewer, fullscreen video, `QuickSwitcher`, and popovers
remain specialized overlays. The image viewer uses the theme's `background`
colour for its canvas and edge fades. It keeps its zoom controls outside
the pan surface and its details panel closed until the user opens it. Media
viewers keep their full-screen mobile presentation. Context
menus retain input-capability selection between floating menus and sheets.
`Dialog` and `BottomSheet` share the internal `ModalSurface` for native modal
lifecycle, focus restoration, backdrop handling, animation, and handle gestures.

## Pane Sections

Use `PaneSection` for groups within a pane, such as profile details, a room notice, or the active call row. Set `label` to show a heading that expands and collapses the section. Put the date and controls such as Edit and Dismiss in `headerActions` so they stay available when the content is collapsed. Supply a stable `persistKey` to remember the choice on this device. Omit the label for an always-expanded row and put its actions in the content.

Use `items` and the `item` snippet for a list. For free-form content, pass `items={[]}` and a `content` snippet. Set `separated` for a divider above the section or `backgroundClass` for a themed background. For an example, see **UI/Layout/PaneSection** in Storybook.

Set `maxHeight` to keep long content in a keyboard-focusable scroll area beneath the heading. Short content uses its natural height. The scroll area of a titled section supplies its named region. A surrounding region with the same label would announce the section twice.

## Standard Pane Pages

Use `CenteredPage` for a single task, such as first-run setup or a welcome
screen. It centers its content horizontally and vertically in the available
pane, with the standard `max-w-pane` width and page padding. Its optional
`header` snippet stays above the scroll viewport. Content taller than the
viewport starts at the top and scrolls normally. Text alignment remains the
caller's choice. Do not add a `pane-page` or `PaneContent` wrapper around it.
See **UI/Layout/CenteredPage** in Storybook for introductions, forms, and tall content.

Use the pane-page composition for primary application pages such as search,
settings, and Server Admin. It gives these pages the same header, scrolling
behaviour, content width, spacing, and panel hierarchy.

```svelte
<PageTitle title={pageTitle} />

<div class="pane-page">
  <PaneHeader title={pageTitle} subtitle={pageSubtitle} />

  <PaneContent>
    <div class="flex flex-col gap-6">
      <div class="list-toolbar"><!-- search field, filters, and actions --></div>

      <Panel title={resultsTitle} noPadding>
        <!-- child-owned collection, table, or result state -->
      </Panel>
    </div>
  </PaneContent>
</div>
```

Follow these defaults:

- `PageTitle` owns the browser title. `PaneHeader` owns the visible page title,
  optional subtitle, back affordance, and icon actions.
- Keep the outer `pane-page` wrapper. This semantic utility lets the pane shrink
  inside the application shell without creating an accidental second page
  scrollbar. It also stops the `PaneHeader` row at the content width, so header
  tabs and actions stay next to the content on wide screens.
- Let `PaneContent` own scrolling, the `max-w-pane` content width, and page
  padding. Do not reproduce those constraints in each route. Set `wide` for a
  browsing page, such as the room directory, to use `max-w-pane-wide`.
  Set `fluid` for server-card grids that fill the available pane width.
- Stack peer sections with `flex flex-col gap-6`. Use a tighter gap only for a
  deliberately dense surface, not as a page-by-page styling choice.
- When a list or table has a search field, put it with the filters and page
  actions in a `list-toolbar` above the panel, not in a panel of their own. The
  search field comes first and takes the free width. The other controls wrap
  below it when they do not fit.
- Keep one compact filter or action in the panel header, where it needs no row
  of its own. The filter field of a matrix also stays there because the matrix
  needs the height. Give that field `w-80 max-w-full`.
- Give peer panels short, descriptive titles. A form panel names the task or
  input group; a list panel names the collection. If a panel title repeats a
  single form field's visible label, keep the field label available to
  assistive technology with the field component's `labelHidden` option.
- Use the default padded `Panel` for forms, prose, summaries, and grouped
  controls. Use `noPadding` when the child owns its work-plane treatment.
  `DataTable` rows are flush and use dividers. A `selectable-list` keeps its
  standard `p-1` inset and `gap-1` so separately rounded rows have clear boundaries.
- Render loading, error, and empty states inside the panel whose content they
  replace. A single full-page availability state may use one untitled panel
  because there are no peer sections to distinguish.
- Use one `LoadingDots` element for a pending content area. Give it a size that
  keeps the surrounding layout stable; the dots stay in its centre. The element
  has an accessible busy state. The dots appear after a short delay, so fast
  loads do not show them. When the user requests less motion, the dots stay
  still.
- Use `LoadingFog` only for pending media: images, video, and link preview
  images. It fills the reserved media frame, and a soft highlight sweeps across
  it. When the user requests less motion, the highlight stops.
- Use `LoadingDots` in the centre of the server sidebar while its first view
  loads. Keep the server header and current-user footer in place.
- A conversation timeline grows from the bottom and has no stable size to
  reserve. Put `LoadingDots` at the bottom of a pending timeline.
- Use `fillHeight` on both `PaneContent` and the single primary `Panel` when a
  dense table or editor should consume the remaining pane height. Ordinary
  forms and document-like pages should remain content-sized.
- Do not nest `Panel` components. Use `surface-box` for compact structure
  inside a panel, and place page-level `Hint` notices above the affected panel.

Panel titles are structural navigation, not decorative headings. Do not omit
them merely because the page header already names the overall feature: the
page title answers “where am I?”, while panel titles answer “what is in this
section?”. One exception applies: an activity list page whose list is the
whole feature, such as the notification list or My Threads, renders the list
directly in `PaneContent` without a `Panel`. Put its controls in a toolbar
above the list or in `PaneHeader` actions.

Panel subtitles follow the title on the same line by default. They use muted
text and align with the title's baseline. When the available width is too
small, the subtitle wraps below the title. This depends on the panel's actual
width, not a viewport breakpoint, and applies to both text and rich subtitles.

By default, `Panel` reserves 18rem for the title before header actions wrap.
Use `compactActions` for a short title and small actions. The title then uses
its natural width, and the horizontal gap narrows below 768 px. Actions wrap
below the title when they no longer fit and stay aligned to the end edge.

Use `Button size="compact"` for actions that must fit a panel's 24 px title
line without increasing the header height. This is a header-specific size;
toast actions and dismiss controls keep `btn-xs` with a 32 px minimum height.

### Settings And Preferences

Server Configuration, server-scoped User Preferences, and App Preferences use
the same page structure. Their different data scopes affect navigation and
state ownership, not the visual treatment of their forms.

- Put settings content in `PaneContent`; do not reproduce its scrolling,
  padding, or width classes on a route-local wrapper.
- Frame every page-level form or independently meaningful control group with a
  titled, padded `Panel`. Keep its validation, status, and actions inside the
  same panel.
- Let the panel span the content column. Apply `max-w-*` to the fields or form
  inside it when a shorter line length improves usability, not to the panel
  shell itself.
- Use `FormSection` only to subdivide a single panel whose controls submit or
  operate as one group. It is not a substitute for the page-level panel frame.
- Stack independent settings panels with the standard `gap-6`, and never nest
  one `Panel` inside another.
- Use `SettingsColumns` from `$lib/components/settings` for a page with two or
  more short form panels. It puts the panels in two columns when the content
  column is at least 48rem wide, and in one column when it is narrower. Put
  related panels in the same column. Keep a wide panel, such as a table or a
  matrix, outside `SettingsColumns`, so that it spans the content column. A
  page with one panel does not use it.

## Semantic Color Language

Use semantic tokens instead of Tailwind palette colors for application chrome.

Generated user avatars use `bg-surface-emphasized` with `text-text` and a
subtle inset ring. The text colour keeps initials readable in both themes.
They follow the selected surface tone and theme. All accounts use the same
neutral styling. Avatar labels use complete Unicode
graphemes for initials or emoji; a user icon is the last fallback. Generation
needs no external service.
Media overlays may use literal black and white where contrast must be
independent of the active theme.

| Meaning                                    | Canonical token  |
| ------------------------------------------ | ---------------- |
| Recommended action, selection, focus, link | `action`         |
| Neutral emphasized control                 | `neutral-action` |
| Positive state                             | `success`        |
| Caution                                    | `warning`        |
| Destructive or failed state                | `danger`         |
| Form validation failure                    | `error`          |
| Server identity                            | `server`         |

The token name describes intent, not visual intensity. Use `action` for the
recommended path and `neutral-action` for an emphasized control that should not
compete with it. Retired `accent` and `primary` color utilities are rejected by
the design-system guardrail.

Focused form fields use the action colour for their border without an additional
glow. Invalid fields follow the same treatment with the error-coloured border.

Form field labels use the body text size with medium weight. Field descriptions
and validation messages are one step smaller (`text-sm`). The required marker is
a small muted asterisk. Do not enlarge field text for one surface with a
font-size override; change the field components instead.

Compact filled controls pair each tone with its `on-*` foreground token.
Prominent action, success, warning, and danger buttons use dedicated fills with
contrast-safe labels. App Preferences → Appearance offers Blue, Cyan, Teal,
Green, Amber, Orange, Pink, Violet, and Grey. Cyan is the default. The saved
accent applies across this browser's registered servers and is restored before
first paint. It does not require a server request or account sync.

Each palette supplies a deeper shade and a brighter shade. `action` uses the
deeper shade in light mode and the brighter shade in dark mode for links,
focus borders, selection indicators, and compact status UI. Pair these filled
indicators with `on-action`. `button-action` uses the deeper shade in both
themes and pairs with `on-button-action` for white labels. Keep the lighting in
contrast checks. Warning, danger, presence, and server identity colours do not
change with the accent. Do not use the selected accent as the only way to
communicate status.

Filled buttons use the same quiet finish as the composer: a faint top highlight
and soft rim over the semantic fill, without a cast shadow. Pressed buttons
change fill. Ghost buttons stay flat. Disabled buttons have no lighting or raised edge.
Icon-only actions in table rows use `IconButton`, so dense action rows stay
quiet. Secondary buttons use a quiet `surface-emphasized` fill and transparent
border space. Filled buttons and Select fields share the `control-raised` finish. Header icons stay flat. Do not add local gloss, blur, transparency, or extra shadows.

Compact standalone composer actions and user-card and participant-card actions, except mode toggles, use
`CompactActionButton`. Their backgrounds are transparent at rest and show
the shared bevel on hover or keyboard focus. Disabled controls remain flat.
The button ignores caller fill classes; mark a pressed toggle with `aria-pressed`,
which colours the icon with the action colour.

### Message details

Use `bg-message-surface` and `border-message-border` for details drawn directly
on a message, such as table headings, cell borders, inline code, and dividers.
These colours use the text colour. They become lighter in dark themes and
darker in light themes. The fill is translucent and blends with the background
beneath it. The border is an opaque mix with `surface`, so table corners and
intersections do not become brighter from overlapping borders. Both stay
visible when a message is hovered or highlighted without separate state classes.

Prose uses these tokens by default, including outside message rows. Keep framed
previews on the preview primitives below. See **UI/Lists and data/MarkdownHtml → Message
details** for normal and highlighted rows, including a narrow layout.

### Inset Frame

**Inset Frame** is the canonical name in the [glossary](../../docs/GLOSSARY.md#ui).
It is a raised rim around recessed content, shared by context menus, palettes,
dialog trays, and preview cards. Its two primitives in `src/styles/content.css` are the source of truth:

- `inset-frame` owns the depth-aware 1px `text/10` border, 8px outer corners, `surface` fill,
  depth-aware lighting, text color, and default 4px rim.
- `inset-content` owns the 6px inner corners, `background` fill, and inset depth.
  It does not set padding or clip content.

The rim fill stays visible at every depth. At Flat, the outer border, bevel
lighting, inset shadows, and inline preview shadows disappear. Border space, padding,
and corners stay the same, so a depth change does not resize content.
Floating menus and hover cards keep their floating elevation at Flat.

The primitives set no width, margin, outer shadow, positioning, or animation.
Consumers retain native semantics and own those choices. `floating-frame` and
`floating-inset` are lower-level lighting finishes, not alternative frame
recipes. Panels and sheets also use these finishes but keep their own geometry.

| Consumer         | Composition                                                                                                                                |
| ---------------- | ------------------------------------------------------------------------------------------------------------------------------------------ |
| `ContextMenu`    | `menu` uses `inset-frame` with small text and a floating shadow. `MenuSection` uses `menu-section`, which adds padding to `inset-content`. |
| Desktop palettes | `command-palette` composes `menu`; results use the same menu sections. Narrow palettes retain their full-pane layout.                      |
| Preview cards    | `preview-frame` adds clipping and a small shadow to `inset-frame`. `preview-content` adds clipping to `inset-content`.                     |
| Hover cards      | `preview-surface` adds width, type size, and floating elevation to the preview frame.                                                      |
| Code previews    | `preview-code` composes the preview frame and scrollable preview content.                                                                  |
| Thumbnails       | `preview-thumbnail` uses the inset content and a thin border, without an outer rim.                                                        |

Dialog trays also compose `inset-frame`, with an 8px rim, and `inset-content`.
Settings Overview cards use `inset-frame` for the card and `inset-content`
for the illustration. The title and description sit on the outer surface.
Server Directory and Neighbors cards use the same composition for their banners,
with a second `inset-content` surface for an optional status footer.
Full-screen media dialogs apply the frame only at desktop sizes; task sheets
keep their viewport-edge geometry.

Change the primitives to change the shared treatment. Do not repeat border,
radius, or fill recipes in consumer utilities. The design-system check enforces
the core frame and section composition boundaries. **Foundations/Inset frame** compares real menu, palette,
and preview components and checks their computed frame styles. Check it in
both themes and at each depth setting. **UI/Media/Preview frames** covers media,
composer rows, code, loading states, and narrow layouts.

### Preview surfaces

Ordinary web URLs show the full URL as inline text and use the same prose and
composer link styles as authored Markdown links.
Long URLs wrap within the message width. Explicit Markdown links keep their
authored labels. Preview metadata must not change the inline text, width, or
line breaks. Load missing hover-card metadata only on hover, focus, or touch
long-press. Loading indicators and fetched titles belong in the floating card
or touch sheet. Composer preview requests keep their existing flow.

### Inline pills

Use the `inline-pill` utilities for compact actions inside text, including
entity links, message links, and timestamp buttons. Use `Pill` for status
labels. Ordinary URLs remain text links.

Keep the small text in a static `Pill` at a contrast ratio of at least 4.5:1 at
all Contrast settings. Use opaque fills so the parent surface cannot change
the contrast. The neutral variants use the standard text contrast as their
minimum. The tinted variants mix their text colour with the theme background.

The utilities work with native links and buttons, including generated Markdown
DOM. Keep navigation, menus, and timestamp dialogs with their existing owners.
Do not add a Svelte wrapper solely to apply these styles.

| Utility                   | Contract                                                                                       |
| ------------------------- | ---------------------------------------------------------------------------------------------- |
| `inline-pill`             | Shell, baseline alignment, regular text weight, shared radius, theme fill, and hover feedback. |
| `inline-pill-main`        | Raised label with 1px vertical padding. Required inside the shell.                             |
| `inline-pill-icon`        | Muted icon beside the label, at 85% of the text size.                                          |
| `inline-pill-meta`        | Optional secondary segment, limited to 40% of the pill width.                                  |
| `inline-pill-icon-image`  | Image-sized icon slot. Combine with `inline-pill-icon`.                                        |
| `inline-pill-main-image`  | Label inset for a server image. Combine with `inline-pill-main`.                               |
| `inline-pill-main-avatar` | Label inset for a circular avatar. Combine with `inline-pill-main`.                            |

The shell uses a borderless surface.
It uses a `surface-emphasized` fill, regular `text` foreground, and a brighter
surface on hover. Do not add decorative borders, rings, or Inset Frame outlines.
Keep keyboard focus visible. The lighter label has a shadow against the dark
backing. The main section has 1px of vertical padding and uses the surrounding
text size. Icons and metadata use 85% of that size.

Entity pills use `inline-pill-icon`, `inline-pill-main`, and optional
`inline-pill-meta` sections. The icon sits beside the title. Metadata sits on
the dark backing and stays within 40% of the pill. Room and user metadata
identifies the server only when it differs from the rendering server.
Message metadata identifies the room when known. Do not repeat the title
as metadata. Pills fit the available width without stretching past their content.

Entity avatars and server icons have a 1px inset without an image border.
Avatars stay circular; use `UserAvatar` with `mutedPlaceholder`.
Pill corners and compact server icons use the shared 6px
`--inline-pill-radius`. Use logical layout properties for RTL.
Use the same treatment in messages and visual-composer previews. Composer
pill widgets are limited to recognised Chatto entity and message links. Other
URLs stay directly editable as text.
Keep timestamp labels on one line. Their owner can use `max-w-none` to preserve
the full date and time. Other labels use `min-w-0 truncate` inside the main
section. See **UI/Status/Inline pills** for the shared treatment, real consumers,
metadata, images, narrow widths, and larger text. Use Storybook's theme and
direction controls to check light, dark, LTR, and RTL variants.
See **Features/Messages/EntityLinkPill** and **Features/Messages/UrlLink** for feature examples.

### Preview frames

Use this family for message code blocks, images, files, audio/video attachments, OpenGraph
cards, social embeds, linked messages, composer previews, and hover cards.
The primitives are semantic CSS utilities. Apply them to the existing native
link, button, media element, or container; do not add a component that changes
its interaction or content lifecycle.

| Utility             | Contract                                                                                                                                   |
| ------------------- | ------------------------------------------------------------------------------------------------------------------------------------------ |
| `preview-frame`     | Outer frame: the context-menu border (`border-text/10`), raised surface, 8px corners, 4px rim, and small shadow. No width or outer margin. |
| `preview-content`   | Recessed content canvas with 6px corners. No padding or dimensions. Use inside a frame for media or a card body.                           |
| `preview-thumbnail` | Compact media or fallback tile inside a row or gallery. Includes the shared border and inset surface. Owners set dimensions and image fit. |
| `preview-surface`   | Hover-card layout: `preview-frame`, 288px width, small text, and floating shadow. Position and motion belong to `FloatingPopover`.         |

Use a 4px rim around media and card bodies. The rim fill stays visible at
every depth, including Flat. The outer border fades with depth and is
transparent at Flat.
Compact file and composer rows can use 8–12px padding for their controls.
Put captions or destination rows on the
outer frame. Do not add the old outline around a preview. Depth settings must
control the same lighting and inset effects as context menus. Preview shadows
also follow depth; floating-menu elevation stays independent.

Preserve image aspect ratios, stable loading dimensions, overflow limits,
keyboard focus, accessible names, and action hit areas. Image thumbnails use
`object-cover`; full images use their existing fit rule. Do not load a player
or contact a third party merely to demonstrate the frame. These utilities do
not change preview fetch, consent, or content-warning behavior.

#### Preview actions

Every preview puts its actions in one place: a small pill in the top end corner
of its frame. This applies to images, video, audio, files, link previews,
social posts, YouTube and Vimeo players, message previews, animated SVG
images, and message code blocks. It applies to viewing actions, such as Pause animation or View, and to
management actions, such as Edit description, Delete, and Remove preview.
`PreviewToolbar` renders the pill. Storybook shows every preview type in
**UI/Media/PreviewToolbar → Preview family**.

- The pill floats over the content and reserves no space. There is no footer
  or action row below a preview.
- With a fine hover pointer and no touch input, the pill shows only while the
  preview is hovered or holds keyboard focus. Touch input always shows it.
- The pill never covers text or Chatto's own controls. A text row or a
  control row in the top part of the frame adds `preview-actions-clearance`,
  which reserves the pill's width. The compact video player's top control row
  does this too. Over a picture, the pill can cover a corner of the content.
  Third-party players, such as YouTube and Vimeo, cannot keep clear of it.
- A one-row card, such as a file or audio card (`attachment-card`), puts the
  pill at the end of its row, centred on it. The row reserves its space.
- A frame with a header row, such as a code block with its language label,
  marks the row with `preview-header`. The pill then sits in that row, and the
  label and the pill share one centre line. Do not grow a header to make room
  below the pill.
- The frame is the positioned `group/preview` element. It learns the number of
  actions from the pill. It sets the clearance width and a minimum width that
  holds the pill. Owners do not measure or size the pill.
- Each action is a direct child of the pill, so the frame can count it. When
  one child groups several buttons, such as the Source and Render tab list of a
  code block, the frame sets `--preview-actions-count` to the button count.
- Do not render a pill without actions.
- Pass viewing actions through the `viewing` snippet. They come before the
  management actions and follow text direction.
- Use `AttachmentActions` for the description and delete icons. The preview
  owner keeps permissions, callbacks, and confirmation dialogs.
- Video playback controls, including Cast, PiP, and fullscreen, stay inside the
  player. Video previews have no separate viewer opener.
- Composer previews, before the message is sent, keep their actions visible.
  They use the same `PreviewAction` buttons at the end of their row. Set
  `active` on an action whose value is set, such as an existing description.
- The attachment viewer is not a preview. It uses `layout="row"` to put its
  controls in its own control bar.

`PreviewAction` uses the shared `icon-action-feedback` utility: icons are muted
at rest and brighten on hover or keyboard focus. Touch input uses larger targets.
Preview actions keep a neutral tone, including the delete icon. Delete
confirmations retain their destructive tone.

Link hover cards use one native link around their image, text, and destination
footer. Use the same navigation rules as their trigger. Keep the card open
while it has keyboard focus; Escape closes it and returns focus to the trigger.
Do not use `role="tooltip"` for this interactive surface or nest links inside it.

`preview-code` composes the frame and scrollable inset for posted code and the
visual composer. Keep its geometry in `src/styles/content.css`, rather than separate editor
and message recipes. `code-frame` adds the artifact layout to this primitive;
the thin header holds the language, copy action, and Source/Render controls.
Source and rendered panels use `preview-content`. Visual fences show only their
output, with no header, tabs or copy action. Animated SVG adds a playback toggle
through `PreviewToolbar` and `PreviewAction`. Its accessible name stays
**Pause animation**; `aria-pressed` exposes the pause state. The zoom viewer puts
this toggle beside its zoom controls. SVG and Mermaid show fitted
images that open the attachment viewer when clicked or activated with the keyboard.
Their frames follow the image dimensions, bounded by the message width and a
height of 30 rem or 60 vh, whichever is smaller. Enlarge small artwork to use the
available width within this height limit. Preserve its aspect ratio. Keep a 44 px
minimum target for extreme ratios; fit the full image inside it.
Pan and zoom belong to that viewer.
Zoom controls and the text Fit action sit in that viewer's footer. ANSI art
keeps its fixed terminal colors on the inset canvas. Composer link attachments
use a `preview-content` row inside `preview-frame`, like posted preview cards.

Full-size attachment viewers, live call tiles, avatars, and server icons keep
their dedicated primitives. Plain Markdown images use the preview frame through
`src/styles/prose.css`; images already inside preview frames are excluded from that rule.

Use **UI/Media/Preview frames** in Storybook to check the family, aspect ratios,
composer rows, loading/failure states, depth settings, and narrow RTL layouts.
Use the Storybook theme control to check light and dark themes. The existing
attachment-action and link-hover stories cover controls and floating behavior.
`embed-frame` is retired and rejected by the design-system check.

All message attachment actions pair `attachment-action-button` with `btn-secondary`
or `btn-danger-secondary` for deletion. The attachment utility sets the square
28 px geometry. One shared renderer arranges these controls in media overlays,
beside audio players, or beside ordinary filenames. Audio and file-card actions stay
visible in a horizontal row. Audio cards wrap actions below the player when space
is limited. Both use `attachment-card` for equal 12 px padding and a 12 px content
gap, with 40 px players and 28 px action controls. Action rows add no outer margin.
Image and video overlays use one horizontal row with 4 px gaps, 8 px from the
top and inline end. Narrow image wrappers reserve room for the actions without
changing the image dimensions.
`attachment-media-frame` puts vertical spacing on the outer wrapper, so child
frame margins do not change the action insets. Video frames use it too.
Image and video action groups appear on desktop hover or keyboard focus. The standard button
tone supplies the fill, border, focus, pressed state, and shared depth finish.
These controls follow the Flat, Kinda 3D, and Very 3D preference.
See `UI/Media/AttachmentActions` in Storybook.
GIF loops use their source proportions and `attachment-media-frame`, with a
24 px minimum on each dimension so the inset stays visible inside the rim.
They do not reserve space for playback controls. Inline videos fit within 480 × 320 px,
with a minimum canvas of 180 × 128 px for controls. `attachment-video-frame`
keeps the canvas at least 8 rem high when the message is narrow. This leaves
space between the action row and playback controls.
Use `preview-media-frame` with `preview-frame` for these players and their
loading placeholders. It applies `--preview-media-ratio` to the inset canvas,
so the rim does not change the media proportions.

### Shared Depth Utilities

`surface-raised` owns the gradient and lit-edge recipe. `surface-lowered` owns
inset shadows. Both live in `src/styles/controls.css` and set depth only: they do not set
colour, radius, layout, outer elevation, or interaction states. Use one depth
primitive per surface. Semantic utilities set the strength and add the rest of
the component treatment. Feature components should use those semantic utilities
instead of adding local gradients or arbitrary inset shadows.

| Utility               | Use                                                                                                                                                                                                                                                                                                                                                                                                                                                            |
| --------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `surface-raised`      | Base raised finish. Semantic utilities set `--lighting-*` strength.                                                                                                                                                                                                                                                                                                                                                                                            |
| `surface-lowered`     | Base recessed finish. Semantic utilities set `--lowered-shadow` and `--lowered-edge`.                                                                                                                                                                                                                                                                                                                                                                          |
| `control-raised`      | Buttons and Select fields; shared shell lighting with disabled-state handling and no cast shadow. Semantic utilities supply fill changes for press feedback.                                                                                                                                                                                                                                                                                                   |
| `option-row`          | Quiet checkbox and radio rows; removes depth when disabled. `option-indicator` supplies the recessed box or circle.                                                                                                                                                                                                                                                                                                                                            |
| `selection-indicator` | Soft lighting on selected checkbox and radio indicators, without a drop shadow.                                                                                                                                                                                                                                                                                                                                                                                |
| `shell-surface`       | User card and call participant cards; soft rim with no button elevation or pressed finish.                                                                                                                                                                                                                                                                                                                                                                     |
| `shell-action`        | Standalone native buttons in the bottom row, such as Start call. Uses the same surface and 48 px minimum height as the composer and user card, with hover, focus, pressed, and disabled states.                                                                                                                                                                                                                                                                |
| `chat-input-surface`  | Composer and sidebar search fields; the same quiet raised `shell-surface` finish as the user card.                                                                                                                                                                                                                                                                                                                                                             |
| `shell-lighting`      | Shared quiet finish for shell surfaces and raised controls. Also lights server gutter artwork without changing the image or intercepting clicks.                                                                                                                                                                                                                                                                                                               |
| `floating-frame`      | Lit panel, dialog, and menu frames.                                                                                                                                                                                                                                                                                                                                                                                                                            |
| `floating-inset`      | Recessed content inside those frames.                                                                                                                                                                                                                                                                                                                                                                                                                          |
| `sheet-frame`         | Touch dialog and menu frames; uses shared depth, shell radius, and safe-area spacing.                                                                                                                                                                                                                                                                                                                                                                          |
| `app-frame-inset`     | Desktop app frame. The outer frame uses a flat `bg-surface` fill with no depth highlight on its edge. Light mode raises the content area with a light upper/left edge, dark lower/right edge, and soft outer shadow. Dark mode keeps the recessed content edge and inset shadow. Higher contrast settings strengthen the edge in both themes. No full-window gradient. The inset overlay passes pointer input through to the panes. Mobile stays edge-to-edge. |
| `accent-swatch`       | Palette samples with their own colour gradient and shared lit edges.                                                                                                                                                                                                                                                                                                                                                                                           |

The shared `--shell-*` theme tokens soften shell bevels in light mode with a
cleaner top highlight, less lower shading, and a small edge blur. Dark mode
keeps its sharper, low-light finish. Composer, user card, pill segments, buttons,
and Select fields all use the same recipe. Buttons
have no cast shadow or inset pressed effect. Secondary buttons keep transparent
border space; Select fields retain their field boundary. Ghost buttons stay flat.
Disabled and loading controls, including button-like links, have no decorative
lighting. See `UI/Actions/Button` → `Shared quiet depth` for a comparison in all three
depth modes.

Keep the `--lighting-*` and `--lowered-*` parameters inside semantic utilities.
Each depth primitive resets its parameters so a nested control does not inherit the
surrounding frame's strength. Colour, radius, and outer elevation remain the
responsibility of the semantic utility. Existing components apply their own
finish; callers must not stack a second finish on them.

Appearance sets `--depth-level` from 0 to 100 on the document root. CSS
derives the registered `--depth-strength` and `--depth-width` numbers from it;
they scale decorative lighting, inset shadows, and bevel width. Level 0 (Flat)
uses zero strength, level 50 (Kinda 3D) uses 0.75 strength and 1 width, and
level 100 (Very 3D) uses 1.75 strength and 1.5 width. Steps between these
interpolate. Changes interpolate over
220 ms, with no transition under reduced motion. The preference is restored
before the first paint. Keep functional boundaries, focus rings, status colours, and
floating-menu elevation independent of this setting.
Decorative preview borders and rim fills follow depth. Compute frame lighting
from the local depth strength and unscaled theme parameters, so local depth
comparisons do not inherit shading from a different depth level.

Accent swatches become solid in Flat, retain their gradient in 3D, and add sheen
in Very 3D. New depth recipes must use these shared parameters instead of fixed
decorative shadow opacity.

### Hover Lift

**Hover Lift** is the shared motion cue for an interactive card or visual choice.
The `hover-lift` utility moves the surface up 2 px over 150 ms on pointer hover
and returns it when the pointer leaves. Server cards, Appearance swatches, and
Settings Overview cards use the same utility. See **Foundations/Hover Lift**
in Storybook and [the glossary](../../docs/GLOSSARY.md#ui).

Apply `hover-lift` to the surface that moves. For a labelled choice, put
`hover-lift-group` on the enclosing label and `hover-lift` on its visual preview.
This lets the whole label trigger the preview without moving the label text.
For cards with hover-driven illustration animations, keep the link fixed:
put `hover-lift-group` on the link and `hover-lift` on an inner surface. This
keeps the pointer inside the trigger at the card edges while the surface moves.
Keep the keyboard focus outline on the control; focus alone does not lift it.
Do not apply the utility to static or disabled cards, dense list rows, or both
a card and its children. It adds movement, not a shadow, fill, or selection state.
Do not override its transform transition with `transition-colors`.

Hover Lift runs only on devices with hover support and when the effective app
motion policy is `full`. It stays still with reduced motion. Illustration
animations inside a card remain separate from the movement of the card itself.

### Other hover feedback

`shimmer-hover` overlays one broad, soft highlight that crosses the surface in
450 ms. It runs once per hover and respects reduced motion. Nested gutter
logos defer to the outer shimmer so the effect does not stack.

Global header controls use `app-header-icon`. Hover highlights only the icon
or text, with no background, border, or lighting effect. Keep the 44 px hit
area and the visible keyboard focus outline. The colour changes with
`feedback-quick`. Text actions such as the version number use
`app-header-text-action` for the same treatment at content width.

For adjacent filter controls, put `SegmentedControl` components directly inside
`segmented-control-group`. The group stays content-sized while the controls fit
on one line. When they wrap, each control fills its line and its option pills
expand with it. Each pill is as wide as its label and gets an equal share of the
free space. Wrapping follows the labels' actual widths, including translated
labels. Do not add wrappers between the group and its controls.

`SegmentedControl` does not truncate labels. When the options do not fit, the
track scrolls sideways and keeps the selected option in view. Use short labels,
so that people rarely need to scroll. The accessible name of the group gives the
context, for example "All" in the notification type filter.

Form inputs and `SegmentedControl` share the `control-frame` utility. It owns
their rounded corners, one-pixel border, and subtle inset shadow. Inputs and
segmented tracks read as recessed surfaces. `segmented-track` softens the track
fill and border, with space around every option. `segmented-selection` uses quiet
shared shell lighting to lift the selected pill above its track. Buttons do
not use `control-frame`.

Page searches use the standard bordered input treatment. Use `TextInput` or
the `bordered` appearance of `ChatSearchInput` when a clear action is needed.
The composer surface remains specific to chat rails.

Use `SearchMatch` to mark the matching text in the rows of a list that the user
filters with text. It wraps each match in a `mark` with the `search-match`
utility: an accent underline without a background. The underline works in both
themes, does not depend on colour alone and does not change the text width. Mark
complete characters of the original text, and give a link that contains marks
an `aria-label` with the plain name. The quick switcher marks matches only in
rooms to join, because a fuzzy match has no clear range. Do not use `search-match` for selection,
links or status.

Surfaces form a small semantic ladder:

### Surface Escalation Rule — Mandatory

> [!IMPORTANT]
> **NEVER INCREASE A NESTED ELEMENT BY MORE THAN ONE SURFACE LEVEL.** A child on
> `background` may use `surface`; a child on `surface` may use
> `surface-emphasized`; a child on `surface-emphasized` may use
> `surface-strong`. Never jump directly from `background` to
> `surface-emphasized` or from `surface` to `surface-strong`. If one level does
> not provide enough separation, add an appropriate border or revise the
> surrounding composition instead of skipping a level.

- Light and dark mode are intentionally asymmetric. Do not infer elevation by
  mechanically reversing luminance between themes.
- In light mode, `background` is the pale primary work plane and `surface` is
  the tinted gray used for anchored chrome, composers, user cards, dialogs, and
  panel frames and headers. These surfaces read as inset and substantial, not
  as white paper floating above the application.
- In dark mode, progressively lighter surfaces provide separation from the
  dark primary plane.
- `surface-emphasized` separates hover states and nested rows from their
  surrounding surface.
- `surface-strong` provides firmer contrast for compact framed UI.
- `surface-selected` is reserved for persistent selection. Pair it with an
  action-colored indicator when selection must be obvious at a glance.
- In light mode, reserve white for form fields or an explicitly reviewed
  paper-like surface; do not use it as the default fill for persistent
  application chrome.

Panel shells provide a `surface` frame around a `background` work plane. Panel
and table headers also use `surface`, keeping padded forms, row rules, nested
controls, and the outer frame visually distinct. Sticky table cells must match
the body background. This contrast is structural, not an additional surface
level.

`Panel` owns the shared inset geometry for admin content. Titled panels frame a
clipped `panel-inset` work plane with `px-1 pb-1`; omitting top padding prevents
the frame gap from visually adding to the title band's bottom padding. Untitled
edge-to-edge panels use the same rule so the gap does not add to a table header's
top padding. Untitled padded panels retain `p-1`. Custom shells
must compose the same structure instead of approximating it.
`DataTable` owns only its scrollable table viewport and keeps a radius when used
standalone or inside padded content. Inside `Panel noPadding`, the panel owns the
single outer radius and clipping boundary: the table viewport becomes square so
preceding controls or notices meet its header without an inset corner. Do not
add feature-local radius overrides for this composition. Dense matrices may keep
an intrinsic content width inside the viewport; ordinary record tables fill it.
To make a table row navigable, put the `data-table-row-link` class on a real
link in a cell that uniquely identifies the record, usually its name. The link
is the row's single keyboard stop and names the row for assistive technology.
`DataTable` forwards plain clicks elsewhere in the row to the link and opens the
link in a new tab for modified or middle clicks. Other links, buttons, and context menus
in the row keep their own behaviour, and a drag selection does not navigate.
Keyboard focus on the link highlights the row. Do not attach click handlers to
table rows or cells, and do not use an overlay pseudo-element: Safari does not
position it within a table row.
Standard record-table headings use `table-header-cell`; matrix headings remain
bespoke because their vertical labels have different spatial needs.
Use `DataTableDateTime` for a date with a time in a cell. It keeps each on its
own line, so a narrow table does not break them.

`MatrixTable` uses `columnHeaderHeight` for the height of the vertical headings
and the start of the scroll fade. The default is 12rem, including padding.
Supply each heading as one element with `dir="auto"`, the full label and a
`title`. Long labels end in an ellipsis. Keep the full text in the accessible
name.

When a matrix container is narrower than 640px, each row label occupies a
separate line above its cells. Labels wrap and stay visible during horizontal
scrolling, as do category labels. Column headings and cells share one native
scroll container so columns stay aligned. Wider matrices keep the sticky label
column. Cells retain explicit associations with their row and column headings
in both layouts.

`noPadding` does not require every child to be flush. `DataTable` uses a
continuous grid, so its header and rows meet the work-plane edge. A
`selectable-list` uses independent rounded rows, so it keeps the shared `p-1`
inset and `gap-1` inside that same work plane. Do not add local padding utilities to
either primitive to make it resemble the other.

Panel title bands use `px-6 py-3`. The horizontal inset aligns titles with
`p-5` panel content after accounting for the frame, while keeping the band
compact. Below 768px, `PaneContent` reduces the top padding of titled panel
content to 4 px, because the flat title band already gives the space. Panels in scrolling flex columns must not shrink below their content.
Room-directory group cards use `Panel` as well; reusable product surfaces must
not assemble `panel-shell` directly when the shared component can express them.
Hoverable rows inside panel insets use the quiet `surface/70` treatment and a
`rounded-md` radius; `surface-emphasized` is too strong for transient hover.

Do not infer a new numeric surface level. Choose the nearest semantic role, or
adjust the owning component when the hierarchy itself is wrong.

Background, surface, border, and neutral text tokens come from the active
surface tone. The user selects one tone for light mode and one for dark mode.
Each tone changes hue and chroma only; lightness stays fixed per theme, so
contrast does not change. Use the semantic tokens, or `--tone-100` to
`--tone-950` for a neutral step that has no semantic role. Do not use
`--color-gray-*` or `--color-neutral-*` for UI neutrals; they ignore the tone.

For text, use `text-text` for normal copy, `text-text-top` for the strongest
heading contrast, and `text-muted` for metadata. Use `link` for inline links.

Use `text-subdued` for lower-priority metadata. This semantic utility applies
Tailwind's `text-current/90`: it inherits the parent's text color at 90%
opacity. At default contrast, this retains readable contrast with the normal
and muted text tokens on the background. Set the source color on the parent,
for example `text-muted`.
It affects text color rather than the whole element's opacity. Do not nest
the utility, because each level reduces the inherited color again. Reserve
it for supporting metadata, not primary content, actions, or disabled states.

The **Contrast** slider in the UI Style section of Appearance's Theme
customisation panel runs from 0% to 100%.
At 50%, the semantic palette keeps its original colours. Lower values soften
text and surface separation; higher values strengthen them. Keep text,
backgrounds, surfaces, and borders on semantic tokens so they respond together.
Accent, status, focus, and depth treatments stay independent of this control.
At 0%, headings, body text, and muted text become deliberately softer in both
themes. Action colours keep their separate contrast.
At 100%, light uses black text on a white background with dark boundaries.
Dark uses white text on a black background with light boundaries. The app frame
and recessed panel edges use the same clear boundary. Range rails use the
shared input boundary.
The Depth and Contrast controls sit side by side in the UI Style section when
it is wide enough and stack when it is narrow.

`RangeField` draws its slider from control primitives instead of native
browser chrome: a slim recessed rail, a lit fill in the primary action colour,
a round raised grip, and optional stop marks from `ticks`. The label and value
sit above the rail, with no field background or padding. The parent owns the
surrounding spacing. The rail sits inside a 44px-high pointer target. Pointer
hover and dragging darken the fill and give the grip an accent halo. A
transparent native range input covers the travel and keeps keyboard, pointer,
and assistive-technology behaviour native. Keyboard focus outlines the grip. Do not restyle a raw
`input[type=range]`; use `RangeField`, and extend it when a variant is missing.

`ProgressBar` shows read-only completion with a recessed control frame, a
continuous lit fill, and a percentage readout. It shares the range control's
fill colour and lighting, without a draggable grip. Values are clamped to
0–100. Reduced motion disables fill transitions. Preview it in **UI/Status/ProgressBar**.

## Components, Utilities, And Tailwind

Components own behavior, semantics, accessibility, and visual variants.
Semantic utilities own reusable visual recipes for native or highly
specialized elements. Raw Tailwind owns local layout.

Caller-provided classes may control placement and composition, such as width,
margin, flex behavior, or responsive visibility. Do not use `!` overrides to
change a component's color, density, radius, typography, or interaction state.
If a legitimate variant is missing, add it to the component and its story.

### Stylesheets

`src/app.css` is the entry point. It loads Tailwind and imports the
design-system stylesheets in `src/styles/` in a fixed order. A later file can
override an earlier one, so do not change the order.

| File                   | Contents                                                                |
| ---------------------- | ----------------------------------------------------------------------- |
| `prose.css`            | Markdown content                                                        |
| `composer.css`         | Composer editor content                                                 |
| `view-transitions.css` | View transitions                                                        |
| `foundation.css`       | Fonts, motion tokens, registered properties, Iconify, custom variants   |
| `themes.css`           | Light and dark themes, accent colours, surface tones                    |
| `tokens.css`           | Tailwind `@theme` tokens                                                |
| `layout.css`           | Pane pages, panels, data tables, selectable lists                       |
| `controls.css`         | Surface depth, buttons, pill buttons, sliders, inputs, choices          |
| `content.css`          | Links, inline pills, Inset Frame, previews, attachments, code frames    |
| `actions.css`          | Message rows, icon actions, sidebar items, feedback, loading indicators |
| `shell.css`            | App shell, composer surface, server gutter, floating frames, menus      |
| `base.css`             | Base element styles and global interaction states                       |

Put a new utility in the file for its area. `scripts/check-design-system.mjs`
reads all of them through the imports of `src/app.css`.

Do not add a Svelte `<style>` block for ordinary component styling. Scoped CSS
is appropriate for keyframes, pseudo-elements, browser-specific behavior, or
third-party content that cannot be expressed clearly with established
utilities. Before adding one, prefer a named utility or narrowly scoped global
recipe in `src/styles/` when the behavior is reusable. The reviewed exception
list lives in `scripts/check-design-system.mjs`; adding to it requires a comment
in the component explaining why Tailwind or a semantic utility is insufficient.

## Action Hierarchy

- `Button` defaults to `variant="action"` for the recommended action.
- Use `neutral` for neutral emphasis, `secondary` for cancellation or quiet
  alternatives, and `ghost` for low-emphasis commands.
- Use `warning` or `danger` when the action itself carries that meaning.
- Use `danger-secondary` when a destructive action must remain visually quiet
  until hover or focus.
- Use `danger-ghost` for a state that becomes a destructive action on hover or
  focus, such as a room directory's Joined state that changes to Leave. It
  rests like `ghost`.
- Administrative settings require explicit submission, including single-field
  and binary settings. Each independent form has Save changes and Discard changes
  actions. Disable Save until the form has valid changes; disable Discard when
  it has no edits. Disable that form during a save, keep drafts after a failed
  save, and warn before leaving with unsaved changes.
- Exception: list order and structure save immediately. This includes the order,
  moves, creation, archiving and deletion of items in a list, such as the rooms
  and links of a room group. Say on the page that changes save immediately.
  Show the new order at once, and restore the server's order after a failure.
  Do not put these actions in one panel with unsaved form fields.
- Room, room-group, role, server profile, account creation, blocked-username,
  member identity, bot profile, own profile and time settings use this pattern
  through `SettingsForm`. Use `DraftField` for a single value. Put Save and
  Discard below all controls that they apply to. Migrate other settings as
  separate changes;
  existing immediate-save forms are not the target pattern.
- Treat each settings panel as one action scope. Its recommended committing
  action uses `action`, whether it submits a form or starts an immediate upload.
  A page can contain one recommended action in each independent panel.
- Use `danger-secondary` for a quiet destructive action beside a recommended
  action. Do not apply a local danger text colour to `secondary` or `ghost`.

`Button` is not the universal representation of every clickable control.
Menus, compact chat hover bars, media overlays, and icon toolbars use their
context-specific primitive.

Context-menu commands use `MenuItem` inside sibling `MenuSection` components.
`ContextMenu` supplies the compact or touch-safe density. `MenuItem` supplies
button and link semantics, optional leading and trailing content, disabled and
selected states, and danger tone. It also aligns an icon with the first line of
a wrapped label. Leading icons are muted, so the label carries the emphasis; a
danger command keeps its icon in the danger colour. Use `sidebar-item` only for
sidebar navigation.

Let the `ContextMenu` gap separate sibling sections. Do not draw a hairline
divider inside a section because it conflicts with the standard surface-gap
separator.

### Detail lists

Show read-only labels and values with `DetailList` and one `DetailItem` for
each detail. Use the `rows` layout for a record that the user reads from top to
bottom, such as a job or an event. Use the `stacked` layout for an overview of
short facts, such as a member or a server connection. Set `mono` for IDs and
other technical values. Narrow side panels and popovers can keep a compact
two-column `dl`, because their width does not follow the viewport.

### Information rows

Show a static fact, such as a custom status, a role list, or a local time, with
`InfoRow`: a muted icon, or an emoji in `leading`, beside the text. `InfoRow`
and `MenuItem` share one geometry. Both use the `menu-entry-layout` utility for
the icon column, gap, padding, and density, and both render
`MenuEntryContent`, which keeps the icon on the first line of the text. So
facts and commands align when they appear together, as in a profile. Use
`MenuItem` for a row that does something; use `InfoRow` for a row that only
tells something.

Put rows directly on a pane in `info-row-list`. Rows carry 4 px of vertical
padding; the list adds 4 px above the first row, so the first text sits about
10 px below a divider or heading. The divider or section that follows supplies
the space below the last row. When the list holds commands, add `gap-1`, as
`MenuSection` spaces them, and `py-2`, so their hover fills keep 8 px from the
dividers around them. Do not tune row spacing with local margins. See
**UI/Lists and data/InfoRow** in Storybook.

Use `ResponsiveActions` from `$lib/ui/responsiveActions` when actions must move
from an inline region to a menu at a container-width cutoff. Set `breakpointRem` and supply
menu ownership, dismissal, and fallback focus callbacks. Attach `observe` to
the container, `inline` to the inline action region, and `trigger` to the
overflow button. Render action snippets from `compact`; keep each action's
state with the host. Call `restoreFocus` when the menu closes. `UserCard`
accepts the trigger attachment through `menu.attachment`.

The supported variants are `action`, `neutral`, `secondary`, `ghost`,
`warning`, `danger`, and `danger-secondary`. Use the variant whose meaning
matches the action.

## Action labels

Apply these rules to actions in context menus, other menus, action sheets, and
buttons:

- Use sentence case for English labels. Capitalize the first word, proper
  names, and acronyms: "Save changes", "Copy user ID", and "Copy server hostname".
- Start with an action verb. Keep labels short, but include enough context to
  identify the action: "Leave room", "View profile", and "Mark as read". Remove
  unnecessary words, such as "this" in "Sign out of this server".
- Use the same label for the same action across menus, action sheets, and
  buttons.
- Describe the action's result. For example, use "Open conversation" when an
  action opens a conversation without sending a message.
- Do not add terminal punctuation. Use an ellipsis (…)
  only when the user must provide more input before the action can proceed.
  Opening a view or asking for confirmation does not by itself need an ellipsis.
- Write labels explicitly in the translation catalogs. Follow each language's
  capitalization and grammar rules; English sentence case does not override
  them. Do not change capitalization through CSS or runtime text conversion.

## Shape, Type, And Motion

Hover, focus, and action-reveal feedback use these tokens from `src/styles/foundation.css`:

| Token                             | Default    | Purpose                                                       |
| --------------------------------- | ---------- | ------------------------------------------------------------- |
| `--motion-duration-feedback`      | `0ms`      | Instant item highlights and action reveals in both directions |
| `--motion-easing-feedback`        | `ease-out` | Timing curve in both directions                               |
| `--motion-duration-overlay-enter` | `100ms`    | Modal and floating context-menu entrance                      |
| `--motion-easing-overlay-enter`   | `ease-out` | Surface entrance curve                                        |

Use `feedback-quick` with explicit transition properties, for example
`transition-opacity feedback-quick`. The utility reads both tokens and disables
transitions under reduced motion. Menu highlights, member-card menu reveals,
row actions, and icon feedback share this timing. Do not add local numeric
durations for these interactions. Keep disabled/pending opacity at 150 ms;
pane movement and toolbar entrance animations have separate timing.

Centred dialogs and floating context menus fade in and zoom from 95% to full size.
Floating context menus close immediately; centred dialogs use a 100 ms exit.
Sheets slide in and out with `--motion-duration-pane`.
Reduced motion skips surface animations. Floating placement uses the full
layout size so the entrance zoom cannot move a menu beyond the viewport.
Touch context menus keep their bottom-sheet presentation.

Link hover cards use `preview-surface`: a 288px-wide `preview-frame` with a
`preview-content` inset and a destination row on the outer frame.
Use 12px content padding,
36px identity images, and preview images up to 120px high. Keep titles to two
lines and descriptions to three.
`FloatingPopover` supports `animate` for these cards. With a parent conditional
block, it uses the shared 180ms compact motion duration to zoom-fade on entry and exit,
keeps the surface in the top layer until exit finishes, and skips motion when
the effective app motion preference requests reduced motion.

- Labelled buttons use `rounded-xl` at every size, matching chat input surfaces.
  Filled icon-only buttons keep `rounded-md` corners.
- `rounded` and `rounded-md` are the default for other compact controls, fields,
  nested rows, pills, and embedded content.
- Quiet close, clear, and header icon controls use `rounded-lg` with a faint
  neutral hover tint and a stronger pressed tint. Keep their keyboard-focus
  outline. Selected toolbar controls retain their persistent fill; disabled
  controls do not gain a hover fill.
- `rounded-lg` also applies to menus, dialogs, panels, and major shells.
- Outside labelled buttons and chat input surfaces, `rounded-xl` is reserved
  for softer product-specific objects, such as server tiles.
- Nested rounded surfaces should be concentric when their padding is small.
- Overlays, rings, and fills that match the corners of their parent use
  `rounded-inherit`, not `rounded-[inherit]`. In `src/styles/`, write
  `@apply rounded-inherit`. The design-system check enforces this.
- Base text is the default. Use `text-sm` for secondary copy and `text-xs` for
  metadata, timestamps, and terse labels. These sizes are 16, 14, and 12 px at
  the browser default on all devices. Input capability changes target sizes,
  not text size: the viewing distance sets the text size, and the operating
  system text settings of the user already apply to it.
- A compact surface uses one text size throughout. Menus, popovers, controls,
  and nested rows must not mix smaller metadata text with base-sized actions;
  express hierarchy with color, weight, spacing, and icons instead.
- Headings use balanced wrapping; short body copy uses pretty wrapping.
- Updating numeric columns and counters use `tabular-nums`.
- Interactive transitions must name their properties. Never use Tailwind's
  bare `transition` utility or `transition-all`.
- On primary touch input, semantic actions use an immediate opacity change and a 1 px
  shift down and right while pressed. The shared rule covers buttons, links, menu and tab actions,
  and checkbox/radio labels. Disabled controls and editable content are excluded.
  `TouchPressFeedback` marks only the innermost action. Release, cancellation,
  movement of 10 px, and lost window focus clear the feedback. It does not
  prevent native input behavior or capture pointers. The shift does not change
  layout spacing. A soft ripple expands from the touch point and fades over
  420 ms. Its own layer clips to the control's rounded shape; other content
  stays unclipped. The ripple finishes after release. Movement, cancellation,
  another press, and lost focus remove it. Reduced motion keeps the opacity
  feedback without the shift or ripple. Mouse and pen input do not trigger these effects,
  including on devices that also support touch.
  Native buttons, links, checkboxes, radios, and ARIA action roles receive
  feedback automatically. Custom actions, including clickable user mentions,
  opt in with `data-press-feedback`. Use `data-press-feedback="none"` on drag
  handles, backdrops, or a subtree that must not receive feedback. Text fields,
  editable content, disabled controls, and plain message text are excluded.
  Native inputs without a wrapping label keep the fade and shift, since they
  cannot contain a ripple layer. Do not delay an action or menu dismissal to
  finish a ripple; a removed control takes its ripple with it.
  Put `data-press-surface` on visible content and `data-press-feedback="surface"`
  on a transparent overlay or proxy action that controls it. Nested actions
  keep their own feedback. Server cards and the message-of-the-day preview use
  this pattern. Reply-preview rows also mark their complete click target.
  Linked `DataTable` rows share the row-click rules and clip one ripple across
  their cells. Other controls in a row retain their own feedback. Inline links
  and mentions use relative offsets for the push-in, so line wrapping stays
  unchanged. Ripple layers sit above control fills; segmented labels share
  the radius of their visible option face.
- Press feedback uses `active:scale-[0.96]` where it does not interfere with
  drag, resize, or text-selection behavior.
- Shared buttons fade disabled/pending opacity over 150 ms in both directions.
  Pill buttons use instant hover colour feedback. Reduced motion skips opacity fades.
- Respect `prefers-reduced-motion` for non-essential animation.
- Wrap conditional compact toolbars in `FadeScale` for a shared 180 ms
  fade and 96–100% zoom with exponential ease-out entry and cubic ease-in-out
  exit, anchored at the bottom start
  corner. Reduced motion skips the transition. The composer formatting bar
  and current-user call toolbar use this component. Use `introOnly` when dismissal must
  release the space immediately, as in the room notice.
- Use `WipeReveal` for the start-call button and active call controls. Pass the
  connected state as `active` for a 320 ms left-to-right wipe with
  a feathered diagonal edge and cubic ease-in-out. Mounting or hiding the
  sidebar does not animate the controls. Reduced motion skips the wipe.
- Keep interactive hit areas at least 40 by 40 pixels unless a dense desktop
  toolbar has a documented non-overlapping exception. `mini-icon-action` is
  the narrow exception for a subordinate icon placed directly beside the text
  or value it acts on; do not use it for standalone or toolbar actions.
- Use `CopyButton` directly beside a value that users can copy. Its
  `mini-icon-action` uses `text-muted` at rest and `text-text` on hover or
  keyboard focus. The success check uses `text-action`. Keep these shared
  colours; do not give copy icons the surrounding value's text colour.

## Input And Responsive Layout

Input capability selects control behavior. Available space selects content layout.
Control spacing follows the primary pointer. A coarse primary pointer uses
comfortable density; other primary pointers use compact density. A mouse-primary
hybrid laptop thus uses compact controls. Use
`comfortable-density` and `compact-density` for target sizes and spacing.
CSS responds to primary-pointer changes automatically. There is no user setting.

Message metadata uses `meta-badge` for shared size and shape. Badges are
26 px high, with 0.5 px vertical padding. Text and reaction badges use 9 px
horizontal padding; icon badges use 7 px. Icon and text sizes stay unchanged.
See **Features/Messages/MessageMetaBar** in Storybook.

Keep capability checks separate from density. `touch-input` matches when
`any-pointer: coarse` matches, including hybrid devices. `compact-input` applies
only when no coarse pointer is available; it does not select density.
`hover-actions` permits mouse hover
actions on hybrid devices, but essential controls must also remain accessible
through touch and keyboard input.

Focus styles follow the last input. iOS Safari matches `:focus-visible` when a
menu moves focus by script after a tap or long-press. `InputModalityTracker`
sets `data-input-modality="pointer"` on the root element after pointer input and
removes it on a key press. The app overrides the `focus-visible` variant, so
`focus-visible:*` utilities need no extra condition. Put a hand-written
`:focus-visible` selector in `@variant keyboard-modality`.

Use `mobile-presentation` for the app frame and task sheets. It requires both a
viewport below 768 px and a coarse pointer. `desktop-presentation` is its inverse:
narrow mouse windows and all wide windows retain the padded frame, rounded inset,
and compact header. The header and drawer offsets share `--app-header-height`.
Safe-area spacing stays separate from that height.
In narrow mouse windows, drawers and their backdrop stay inside the rounded
work plane, including during animation. Measure that plane for swipe distances.
Narrow touch windows keep viewport-based drawers and device safe-area offsets.

Use Svelte's `MediaQuery` with `NARROW_TOUCH_QUERY` from `inputMediaQueries.ts`
when a component needs a reactive presentation decision. Keep this query and
the CSS variants in sync. Do not select a layout from a device name or the last
pointer event. Menus can remain floating when hover is available;
command and emoji targets follow primary-pointer density at every width.
Keep the existing primary-pointer checks for keyboard and autofocus defaults.
Mouse-primary hybrid devices retain mouse keyboard behavior. Frame presentation
continues to use touch capability and width; control density does not
change drawers, bottom sheets, or gesture support.

Keep width or container queries for pane columns, navigation collapse, resize
handles for docked panes, toolbar overflow, compact labels, header wrapping,
autocomplete width, media viewers, and form/card grids. These rules prevent
content from exceeding its available space. Timeline row spacing and rounded
highlights follow presentation instead of width alone.

Chatto deliberately uses browser/platform text rendering. Do not add global
font smoothing. Keep the browser's default root text size on mobile as well as
desktop. In narrow touch-capable windows, room and thread timelines add `px-1`
padding around their rows to give avatars and message content more space at
the screen edges.

On iOS, the Home Screen app uses the `default` status-bar style so the system
places web content below the status bar. Do not use `black-translucent`, which
allows the status bar to cover web content. Keep the root layout's safe-area
padding for browser and device layouts that expose these insets.
The `html` and `body` backgrounds use the frame's `surface` colour so system
bars that sample the page match the app frame. The early theme script and
display preferences keep the root background and `theme-color` hint in sync.
The app header is sticky with an opaque `surface` background so WebKit can
extend its colour into the top system bar. A page background alone does not
meet WebKit's fixed-or-sticky header condition for this colour extension.
On mobile, a fixed one-pixel `surface` at the bottom edge provides the same
colour source for Safari's bottom toolbar. It does not receive pointer input
or take layout space, so it cannot block controls or reduce the composer area.

Set `collapseActions` on `PaneHeader` to collapse its `actions` snippet behind
a three-dot button when the pane is narrower than 32 rem. Room headers use `collapseActions="wide"` to give the title more space and collapse actions below 48 rem. Header icon buttons,
back links, and labelled panel controls have targets at least 44 px wide and
44 px high in comfortable density. Compact controls stay 40 px high.
Icon sizes do not change.
Both sizes fit inside the existing 56 px header row.
Below the 1024 px room-layout breakpoint, thread and room-extras overlay
headers show one back arrow before the title and no trailing close icon.
The arrow exits the current level: a member profile returns to Members,
and a fullscreen call returns to its panel. Desktop headers keep their
existing controls. Placement follows layout width; target size follows
the primary pointer. Mirror the back arrow in right-to-left layouts.
Use `actionsLabel` for a context-specific accessible label.
The button expands the actions inside the pane
header; the room title truncates as needed. A second press or Escape collapses
the actions. Wider panes keep the actions beside the title.
Use the optional `collapsedActions` snippet for important actions that must
remain visible while collapsed. Room headers use this option for active calls.
When a call is active, the collapsed header keeps the call button visible
beside the three-dot button. It uses the same active-call colour and pulse as
the expanded toolbar.

Call controls use `PillButtonGroup` in the app header. `app-call-bar` sets a
30 px height, with 18 px glyphs and 32 px media buttons. Narrow windows use 28 px
buttons. Touch input uses a 40 px height and 40 px buttons, so the frame makes a
44 px row. `app-call-frame` is a flat, dark track that separates the group
from global navigation. The header buttons have no depth lighting at any depth
setting: controls show a fill only on hover.

The first button names the call room and opens it. The room-type prefix, such as
`#`, is muted. With more than one registered server, a compact `ServerLogo`
comes before the name. A green dot shows a healthy
call, and a Wi-Fi glyph shows a poor or lost connection. `VoiceActivity` glows
behind the button while the user speaks. Narrow windows show only the status.

Microphone, camera, and screen share follow one rule: `pill-button-live` while
they send media, and a neutral, slashed glyph while off. Microphone and camera
are toggles with a stable name and `aria-pressed`. Leave is a plain button with a red
hang-up glyph. Screen share hides where the
host cannot capture a screen, unless a share is running.

The app header and room header hide in narrow touch-capable windows while the shared
viewport detector reports an open software keyboard. They return when it
closes. `PaneHeader` opts in with `hideOnKeyboard`; thread and settings headers
stay visible. The `keyboard-hide-mobile` utility removes the complete header
from the layout without an animation. Input focus alone does not hide it.

Controls use solid semantic fills, with quiet shell lighting on filled buttons;
borders define structure, and shadows are reserved for genuinely floating or
raised surfaces. Do not use decorative one-sided accent borders or inset edge
stripes on cards, rows, panels, or selected states. When a boundary is needed,
keep it uniform around the element; communicate selection with fill and the
control's indicator.

## Storybook Contract

Every public reusable component under `src/lib/ui`, `src/lib/ui/form`, and
`src/lib/components/admin` should have a story. Internal helpers may omit one
when their parent component demonstrates the behavior.

Stories should:

- show realistic variants and important states;
- work in both light and dark theme;
- use `asChild` for stories containing markup;
- include narrow-layout examples for responsive primitives;
- keep fixture copy literal and local to the story.

Give each story a title in one of these groups:

- `Screens` shows complete screens.
- `Foundations` shows colours, typography, utilities, and shared behaviour.
- `UI` contains generic building blocks in `Actions`, `Forms`, `Layout`,
  `Lists and data`, `Media`, `Overlays`, and `Status`.
- `Features` contains components with Chatto content in `Accounts`, `Admin`,
  `Composer`, `Messages`, `Navigation`, `Rooms`, `Servers`, `Settings`, and
  `Voice`.

When the story file is next to a component with the same name, end the title with
the component name, for example `UI/Actions/IconButton`. Use a short topic name
for other stories. Add `tags: ['autodocs']` to get a documentation page. Omit the tag
when a story opens a dialog immediately, because the dialog covers that page.

Literal story fixture copy is exempt from application translation catalogs.
Strings added to production components and routes are not exempt and require
British English and German messages, plus US English overrides where wording
differs.

## Regression Coverage

- Storybook is the component-state catalog. Add stories for reusable public
  components and cover meaningful variants, disabled/loading/error states, and
  narrow layouts where applicable.
- `e2e/accessibility.test.ts` scans representative public, chat, settings,
  mobile, admin, and dialog states against WCAG A/AA axe rules. Fix violations
  at their source; do not add blanket exclusions.

## Public Surface

Outside `src/lib/ui`, import design-system components and `.svelte.ts`
modules through a public entry point:

| Entry point                 | Contents                                                             |
| --------------------------- | -------------------------------------------------------------------- |
| `$lib/ui`                   | General primitives, menus, motion wrappers, and context-menu helpers |
| `$lib/ui/form`              | Form controls, validation helpers, and form state                    |
| `$lib/ui/toast`             | The `toast` API and toast components                                 |
| `$lib/ui/matrix`            | Permission-matrix table, headings, and cells                         |
| `$lib/ui/attachments`       | Attachment viewer modals and previews                                |
| `$lib/ui/code`              | Syntax-highlighted code display                                      |
| `$lib/ui/responsiveActions` | Container-width action layout, menu dismissal, and focus recovery    |

`scripts/check-design-system.mjs` rejects direct `.svelte` and `.svelte.ts`
imports into `src/lib/ui` from other code. Specs and stories may import
implementation modules directly, for example to mock them. Inside `src/lib/ui`,
import modules directly, not through an entry point, so that the entry points
do not import themselves.

The entry points are barrels, and the bundler keeps every component that a
barrel re-exports. Give a heavy, specialized primitive its own entry point, as
`$lib/ui/attachments` and `$lib/ui/code` do, so that `$lib/ui` stays small.
Run `mise build-frontend` and compare the route budgets when you add one.

When adding a public primitive:

1. Export it from the appropriate entry point.
2. Add a component-level usage comment for non-obvious behavior.
3. Add or update its Storybook story.
4. Add a browser component test when DOM behavior, context, focus, or Svelte
   runtime behavior could regress.
5. Run the Svelte autofixer, relevant tests, and the Storybook build.

## Exceptions

Raw palette colors, arbitrary dimensions, fixed positioning, and component
style blocks are expected in a few specialized areas: media overlays, rich-text
editing, viewport/safe-area chrome, and content whose geometry comes from
external media. Keep those exceptions local and document why the semantic
system does not apply.

### Reviewed Exceptions

Settings Overview artwork uses scoped keyframes in `SettingsCardArtwork` and
`SettingsDestinationArtwork`. SVG pivot points, stroke drawing, and coordinated
scene motion belong to these illustrations rather than shared UI utilities.
Scenes animate only while their card has pointer hover. They stay still on load
and keyboard focus, and return to their still state when the pointer leaves.
Reduced-motion preferences disable the animations.

The design-system audit (#1647) confirmed these exceptions. Do not convert them
to the standard primitives unless their purpose changes.

| Area                                | Exception                                                                                                                                                                 |
| ----------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Media overlays and viewers          | Literal black and white in `FullscreenVideoOverlay`, `VideoThumbnail`, `NativeScreenShareDialog`, and badges over real thumbnails.                                        |
| Untrusted HTML previews             | `AttachmentPreview` keeps a white canvas because untrusted HTML expects a white default page.                                                                             |
| Modal and drawer backdrops          | `backdrop:bg-black/50` and the mobile drawer scrim work in both themes.                                                                                                   |
| Server identity and theme samples   | Generated server-logo gradients, accent swatches, and surface-tone samples show fixed colours on purpose.                                                                 |
| Wordmark easter egg                 | `SimulatedChattoWordmark` is a canvas game with its own palette and physical coordinates.                                                                                 |
| Specialized text entry              | `QuickSwitcher`, `EmojiPicker`, and `ChatSearchInput` keep raw search inputs. Accent and tone pickers keep visually hidden radios behind their swatches.                  |
| Time zone suggestions               | The composer timestamp picker keeps a native `<datalist>` for time zones. `Combobox` would open a second floating layer above the context menu.                           |
| Rich-text editor chrome             | `TipTapEditor` keeps its invisible code-language `<select>`, measured corner positioning, and scoped ProseMirror styles.                                                  |
| Chat hover bars and quick reactions | `MessageHoverBar` and `MessageActionMenu` keep compact native buttons at 28 px for dense desktop hover actions.                                                           |
| Attachment actions                  | `attachment-action-button` pairs with a `btn-*` tone by design.                                                                                                           |
| Physical coordinates                | `FloatingPopover`, `SegmentedControl`, `ZoomableImage`, `TopOverlayNotice`, centred overlays, media controls, and the app-header title-bar insets use physical positions. |
| Custom native dialogs               | `QuickSwitcher` owns a native `<dialog>` for the command palette.                                                                                                         |
| First-run setup                     | `setup/+page.svelte` uses a pane page instead of `AuthLayout` because it runs inside the client shell.                                                                    |

## Automated Guardrails

`pnpm check` runs `scripts/check-design-system.mjs`. It rejects retired and
unknown colour tokens, raw palette colours, non-existent logical corner
utilities, hand-built button recipes and inline links, raw selects and text
areas in feature code, redundant or non-standard right-to-left utilities,
accessibility icons for descriptions, unreviewed `<style>` blocks, public
design-system components without a story, and story titles outside the known
groups.

Each reviewed exception is listed next to the check that it bypasses, with a
reason. Do not add an exception only to make the check pass: fix the cause, or
record a reviewed exception with its reason.

## Initial Page Reveal

The app layout reveals the first page with a short, staggered fade and scale.
It runs once per full page load. Route changes and later content updates do not
start it again. Reduced motion skips the reveal; keyboard or pointer input stops it.

Shared pane and authentication components mark sections with `data-page-reveal`.
Use this attribute to split a custom page into smaller reveal sections. The
layout animates separate sections, never a parent and its children together.
Keep content visible in its base styles. Do not add a second entrance animation
to a page.

Before the initial route is ready, the HTML shell shows soft, blurry neutral
blobs that drift across the viewport.
Its critical styles are inline so it does not wait for application assets. It
uses the background and emphasized-surface theme tokens, with matching light
and dark fallbacks before CSS loads, and stays static with reduced motion. A
faint, centred CHATTO wordmark uses a fixed system font to prevent size changes
when application fonts load. When the app layout mounts, the shell fades and
scales out while the page sections appear below it. The app removes the shell
when this transition ends. Keyboard or pointer input ends all startup
animations and shows the complete page immediately. Automatic form focus does
not stop the reveal. Reduced motion removes the shell without a transition.

Server banners use an 8 px inset from the sidebar edges and header (`px-2 pt-2`),
with `rounded-lg` corners on the image. They use no separator, bevel, gloss
overlay, or outer shadow. Display the complete image at its original aspect
ratio, with no height cap. Server operators control the banner proportions
through the uploaded image.
