# ADR-109: Compute Badge Attention from Projections

**Date:** 2026-09-27

## Status

Accepted. Amends [ADR-076](ADR-076-deterministic-notification-occurrences.md).

## Context

ADR-076 stored Badge attention as one latest-value marker for each user, room,
and thread in `RUNTIME_STATE`. The notification materializer wrote the marker
for every Badge recipient of every source. Room messages use Badge by default,
so each root message wrote one marker for each room member. The marker was
written even when the member already had unread Badge attention.

On a production server with rooms of up to 1,193 members, these writes added
about 150,000 to 220,000 `RUNTIME_STATE` stream sequences each day. The bucket
held 119,000 live keys across 14.9 million sequences. The sparse message
blocks slowed startup and increased memory while watchers loaded them.

The marker only answered one question: does this user have Badge attention in
this room or thread? The Server Content View (ADR-089) consumes the
facts that answer it: messages, mentions, reactions, retractions, thread
follows, membership, notification policy, and RBAC.

## Decision

Compute Badge attention when it is read. Do not store per-user Badge state.

The notification source component keeps a Badge source index. It records
root messages, thread replies, and the sources that address one user: direct,
role, `@here`, and `@all` mentions, replies to the user's messages, and
the first reply in a thread that the user started.
It also records when each membership, account and universal room began.
It stores IDs as handles and keeps no message content.

Room Timeline supplies the room, thread and author of a post even after
the source expires. It records an explicit retraction only if the post
already exists. Key destruction can hide the content but does not count
as an explicit retraction for Badge attention.

Threads supplies the current followers and the EVT sequence at which each
follow began. A repeated follow keeps that sequence. A follow after an
unfollow starts a new range. The notification source component uses the
posted reply order from Threads to identify the first reply. An imported or
retracted first reply still occupies that position.

A source gives a user Badge attention when all of these are true:

- The source's cause resolves to Badge under the user's current notification
  policy.
- The user can see the source now, with the same visibility rules as
  occurrences. A direct mention also accepts interaction-scoped read access.
- The source is after the start of the user's current membership. For a
  followed thread, it is also after the follow began.
- The latest applicable read boundary does not cover the source. Room and
  thread sources inherit both the shared room boundary and the server
  boundary. An automatic room read covers only the room timeline.
- The user did not create it. It is not retracted, and it is younger than 90
  days. An echo or historical import is never a source.

A room query includes the room's threads. The first reply in a thread counts
for the root author unless the author explicitly unfollowed the thread,
because posting that reply follows the thread for the author only afterwards.

Read boundaries remain in `RUNTIME_STATE`. Badge attention uses current visibility only, so an unread message
counts again when the user can read it again. Recording a boundary for every
user who cannot see a source would reintroduce per-message writes.

The index keeps each list in stream order and drops sources older than 90
days when it appends to that list. A query scans each list from the newest
source. It stops at the first source that gives attention, or at the first
source at or below the membership start, the follow start, or the read
boundary of the list's scope.

Realtime hints remain content-free:

- For each Badge recipient of a new source, the materializer compares the
  attention without and with the source. It sends a hint only when the source
  turns attention on.
- A retraction compares each possible recipient's attention with the message
  counted as not retracted against the current attention. It hints the users
  whose attention ended.
- A notification policy change compares the actor's room attention in the
  policy scope before and after the change and hints the changed rooms. A
  manual follow or unfollow hints the thread.
- Role, permission, room-group, and universal-room changes send no hints. They
  have realtime events of their own, and clients read their rooms and
  notifications again when they receive one (#4121). Before 2026-12-22, changes
  for one user or one room sent hints.

## Consequences

- A root message no longer writes one `RUNTIME_STATE` key for each room
  member. The materializer writes nothing for Badge.
- Badge attention follows current state. Changing a notification policy clears
  or restores attention at once. Unfollowing a thread clears its attention.
  Following a thread shows only replies posted after the follow.
- After a user regains read access, unread messages from before and during
  the loss can give attention again.
- The Badge index keeps recent room and thread sources in stream order.
  Each entry stores the message handle, actor handle, sequence and creation
  time. Reads can skip old or own posts before checking Timeline. A sweep
  removes expired sources from quiet threads. Snapshots omit sources older
  than 90 days relative to the newest indexed source.
- The admin metric `badge_sources` counts retained room and thread list
  entries. Timeline owns the full post history. The earlier production
  measurements of memory and read time predate this change.
- Existing `notification_unread_marker.*` keys are no longer read or written.
  They expire through their 90-day TTL.
