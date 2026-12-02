# FDR-015: Administration

**Status:** Experimental
**Last reviewed:** 2026-12-02

## Overview

Administrators can inspect registered accounts through a directory and a page
for each account, remove a user's profile picture, and edit public site text in
Appearance.
Authling uses one administrator flag per account and an operator-controlled
email override. There are no roles, groups, or configurable permissions.

## Behavior

- An administrator sees an Administration link in the site header on every
  page except consent.
- The directory shows each user's profile picture and name, account ID,
  registration time, and the source of administrator access. The name is the
  full name, or the preferred username if there is no full name. The directory
  shows no email address.
- The directory loads 50 users
  at a time. When the end of the table scrolls into view, the next 50 users
  load below it. Without JavaScript, a link at the end of the table opens the
  next 50 users.
- The Access, Registered, and Account ID headers sort the directory. The first
  page shows the newest registrations first. Select a header to sort by that
  column; select it again to reverse the order. Registration starts with the
  newest, other columns in ascending order. Access sorting puts administrators
  first. Account ID breaks ties. Email and name do not sort.
- The sort, order, and page number are URL query parameters. The URL contains
  no personal data. Unknown values return an error.
- The directory uses one compact line per user. Account IDs are truncated in
  their column; the full value remains selectable and available in its title.
  Registration times and configured-access details appear in cell titles.
  On narrow screens, the table scrolls horizontally by pointer or keyboard
  without widening the page.
- The name in each row links to the account's page at
  `/admin/accounts/{id}`. It shows the picture, the name, the preferred
  username when the name is a full name, the email address,
  access, registration time, account ID, and the account's active browser
  sessions: start, last activity, and expiry
  ([FDR-009](FDR-009-browser-session-management.md)). An unknown or deleted
  account returns 404 to administrators.
- The account page's Activity panel lists the account's history, newest
  first: sign-ins and sign-outs, account creation, profile, picture, email,
  and password changes, app authorizations and revocations, administrator
  access changes, and deletion requests. Each entry shows what happened and
  when. An entry that an administrator caused links to that administrator's
  page. The panel shows the newest 100 entries and says when it leaves out
  older ones.
- Account creation and email changes show the email address at that time.
  App authorizations and revocations show the app name. Other entries show no
  personal data.
- Password sign-ins and sign-ins after a password reset are recorded before
  the browser session starts; when Authling cannot record one, the sign-in
  fails. Explicit sign-outs are recorded after the session ends; when
  Authling cannot record one, the sign-out still succeeds. Expired sessions
  and sessions ended by a password or email change have no sign-out entry.
  Entries contain no IP address, browser name, or location.
- The header logo returns signed-in users to their account page. It does not
  sign them out. Signed-out visitors go directly to sign-in.
- Signed-out users must sign in. Other users cannot read the directory.
- Deleted accounts do not appear. Directory responses must not be cached.
- The stored administrator flag defaults to false for existing and new users.
- An account whose current verified email matches the configured administrator
  list has access even when its stored flag is false. Matching follows the
  account email comparison rules. The interface identifies this override.
- The operator can set the list in TOML or through an environment override.
  Changes require a restart on every replica. The browser cannot change it.
- Changing away from a configured email removes the override. A new account
  that verifies that address receives it. The override follows mailbox control,
  not a permanent account ID. It does not bypass authentication or deletion.
- The Users and Appearance sections share navigation. Appearance provides
  editing and saving for site name, description, and sign-in introduction, as
  specified in FDR-014. Only current administrators can edit or save.
- For an account with a profile picture, the account page has a **Remove
  picture** action. The picture is public data
  ([FDR-011](FDR-011-account-profile.md)), so showing it discloses nothing that
  its URL does not already make public.
- **Remove picture** is a same-origin form POST. It returns to the account
  page. The command checks current
  administrator access before it appends the removal event, and the event
  records the acting administrator's account ID. A cleanup job then deletes
  the stored object. The picture URL returns 404 at once.
- Picture removal is the only change that administration makes to accounts. It does not let
  administrators change other user data or administrator flags.
  Administrator access has no effect on connected apps.

## Design decisions

### One administrator flag

**Decision:** All administrative pages use the same administrator check.
**Why:** This product does not yet need delegated administration.
**Tradeoff:** Administrators have equal access to the current admin surface.

### Operator access remains independent

**Decision:** The configured email list grants access without a stored assignment.
**Why:** Operators need an access path that browser-managed flags cannot remove.
**Tradeoff:** Operators must protect the listed mailboxes and maintain the list.

### Show names in the directory, emails on the account page

**Decision:** The directory shows the full name, or the preferred username,
and the profile picture, but no email address. The account page also shows
the email address. Name and email do not sort.
**Why:** Administrators need to recognize a user at a glance, and they need
the email address to help a user or to act on a report. Names and pictures
are profile data that the user chooses to show to connected apps
([FDR-011](FDR-011-account-profile.md)); the picture is public. Keeping email
addresses off the directory means browsing many accounts does not show them.
**Tradeoff:** Every administrator can read any user's email address on the
account page. There is no extra verification or disclosure audit. Administrators
cannot find a user by email, and the directory does not yet sort or search by
name.

### Page numbers instead of cursors

**Decision:** The directory uses page numbers, not cursors.
**Why:** One page parameter works for every sort order and contains no
personal data.
**Tradeoff:** Registrations and deletions while an administrator scrolls
shift later pages. The browser drops loaded rows for users that already show.
A user can be skipped when an account is deleted until the page reloads.

### Picture removal without other account edits

**Decision:** Administrators can remove a profile picture, but cannot edit
other account data.
**Why:** A hosted instance serves user images from its own domain. An
operator must be able to remove an unacceptable picture quickly
([ADR-011](../adr/ADR-011-profile-pictures-in-nats-object-store.md)). Removal
only deletes public data that the user can upload again.
**Tradeoff:** Removal needs no recent authentication. The removal event
records the administrator, so the action is auditable.

### Session timestamps for administrators

**Decision:** The account page shows the account's browser sessions to
administrators. People do not see their own session list.
**Why:** Without browser names or locations, a session list does not help most
people. Administrators need it to understand account activity, for example
after a report of a compromised account.
**Tradeoff:** Administrators see when a user signs in and is active. The
timestamps are bounded by the 90-day session lifetime and contain no device or
network data.

### Activity with sign-ins and decrypted details

**Decision:** The Activity panel reads the account's events. Sign-ins and
sign-outs are recorded as audit-only account events. The panel decrypts the
email addresses in account creation and email changes and the app names in
app authorizations.
**Why:** Administrators need the account's history to help a user or to act
on a report of a compromised account: when it signed in, which address it
used, and which apps it authorized. A sign-in is a durable security fact, so
it belongs in the event log ([ADR-001](../adr/ADR-001-event-sourced-nats-architecture.md));
the session itself stays expiring runtime state.
**Tradeoff:** Every administrator can read an account's sign-in times, past
email addresses, and app names, with no extra verification or disclosure
audit. Sign-in times stay in the event history permanently, including after
account deletion; deletion makes the email addresses and app names
unreadable ([FDR-013](FDR-013-account-deletion.md)). Each sign-in adds an
event, which the sign-in rate limits bound.

## Open questions


- Decide if administrators can end an account's browser sessions, and which
  audit record that action needs.
- Before adding flag-editing actions, define recent-authentication checks,
  last-administrator protection, and an audit record of the acting administrator.
- User suspension and account edits remain future work.
- Decide whether reading an account's email address or Activity needs an
  audit record or additional verification.

## Related

- [ADR-009: Live Presentation Settings](../adr/ADR-009-live-presentation-settings.md)
- [FDR-014: Site Identity](FDR-014-site-identity.md)
- [FDR-002: Verified Email Signup](FDR-002-verified-email-signup.md)
- [FDR-007: Verified Email Change](FDR-007-verified-email-change.md)
- [FDR-013: Account Deletion](FDR-013-account-deletion.md)
- [FDR-011: Account Profile](FDR-011-account-profile.md)
- [ADR-011: Profile Pictures in a NATS Object Store](../adr/ADR-011-profile-pictures-in-nats-object-store.md)
- [ADR-003: Server-rendered UI](../adr/ADR-003-server-rendered-templ-ui.md)
