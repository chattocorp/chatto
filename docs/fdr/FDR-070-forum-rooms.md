# FDR-070: Forum Rooms

**Status:** Active
**Last reviewed:** 2026-12-07

## Overview

A Forum room is a channel room that holds titled topics instead of a flat
timeline. Each topic is a thread. Its root message starts the topic, and its
title names it. Forum is a third Room Format, beside Chat and Call (FDR-019).
This record describes the server, protocol, and bundled frontend behavior
from [#988](https://github.com/chattocorp/chatto/issues/988).

Thread titles are a generic thread property. A thread in a Chat or Call room
can also have a title. A Forum room requires it.

## Behavior

- **Forum format.** A room manager selects Forum when they create or edit a
  channel room. The server advertises the `forumRooms` feature. Clients that
  do not know Forum show the room as Chat.
- **Required threading.** A Forum room always uses Threading Mode Required.
  When a room becomes Forum, the server appends the Required mode in the same
  atomic batch as the format change. The server rejects every other mode while
  the room is Forum. When a Forum room becomes Chat or Call, it keeps
  Required, unless the same settings request selects another mode.
- **Topics.** Each root message in a Forum room starts a thread with a title.
  The server rejects a root message without a title. Replies go into the
  thread. Channel echoes ("also send to channel") are rejected, because a
  Forum room has no room timeline to show them.
- **Thread title.** A title holds 1–200 visible Unicode code points. The
  server trims it and stores it in NFC form. It rejects control characters
  and line or paragraph separators. A client sets the first title in
  `CreateMessage` with the post that starts the thread. `ThreadService.UpdateThread`
  changes it later with the update-mask path `title`. An empty or reset title
  removes it. A thread in a Forum room must keep its title.
- **Title authority.** The root author can change the title while they can
  edit the root message: within the message edit window of 3 hours. A member
  with effective `message.manage` can change it at any time. The title
  follows the normal edit rights of the root message.
- **Reads.** `ThreadSummary.title` carries the title in timelines, thread
  reads, followed threads, and the result of `UpdateThread`. The realtime
  event `threadTitleChanged` carries the new title to members who can read
  the thread. An absent title means that the thread has no title, or that
  the title is not available.
- **Room thread list.** `ThreadService.ListRoomThreads` lists the threads of
  one room with their root messages, ordered by latest activity or by
  creation. It uses offset pages. It applies the same membership, read
  modes, and private-room history boundary as other thread reads. It omits
  threads whose root message was deleted.
- **Unread state.** Forum rooms use the unread rules of threads. This feature
  does not change them.

### Bundled frontend

The bundled frontend shows the forum view when the server advertises
`forumRooms`. Otherwise it shows a Forum room as Chat.

- **Topic list.** The default screen of a Forum room lists its topics in
  dense rows. A row shows the title, the author, and the creation date. Its
  end side shows the reply count, the latest activity, and up to three
  participant avatars. The title is bold, and a dot shows, when the topic has
  unread replies. A switch sorts the list by latest activity (the default) or
  by newest topics. The device keeps the selection. The list loads more
  topics when the reader scrolls to its end.
- **Live updates.** A change does not move rows under the reader. A pill,
  such as "3 updated topics", shows the changed topics in their sort
  positions and scrolls to the top. When the top of the list is visible, the
  list shows changes at once.
- **Room read state.** While the top of the list is visible in a focused
  window, the frontend marks the room read up to the newest topic. Replies
  stay unread in their topics until the reader opens them.
- **New topic.** "New topic" shows only when the viewer may post root
  messages. The empty list has the same action. The new-topic page at
  `[roomId]/new` has a title field and the post composer as one form, in the
  reading column of the topic page. "New topic" is the title of the room
  header, and the room is the subtitle, as on a topic page. "Create topic"
  starts the thread with its title, and the topic page opens. Cancel goes back
  to the topic list. The title and the body stay as a draft for the browser
  session when the viewer leaves the page, also through Cancel.
- **Back to topics.** On a topic page, the new-topic page, and the chat
  timeline of a Forum room, the room header shows a back arrow, "Back to
  topics", before the room name. It shows at all widths, because it is
  navigation inside the room, not the back link of a detail page with
  sidebar navigation. The topic list has no back arrow.
- **Topic page.** A topic opens at the thread URL. The topic title is the
  title of the room header, and the room, with its icon, is the subtitle. A
  long title truncates; its full text is the tooltip and the heading text.
  The browser title is "Topic title · Room". While the opening post loads,
  the header shows the room name. A thread without a title shows the first
  line of its opening post, or "Untitled topic". The topic list uses the same
  fallback. The follow action is in the room header, before the other room
  actions. The page reads from the top like a document, in a column of about
  720 px at the start side of the pane. Narrow screens use the full width with the normal gutter. The
  posts, the topic summary, and the composer share the column. The page has
  no second title.
- **Posts.** Each message shows as a flat post. The avatar is in a gutter at
  the start. The header row shows the name, the most senior role, and the
  date and time: "Today 12:46", "Yesterday 12:46", or "3 Dec 2026, 12:46" in
  the viewer's time settings. The body is below the header, in line with the
  name. A thin line separates the posts. The page has no day separators.
  Posts keep all message features: attachments, previews, reactions, edits,
  deletion, reply attribution, and pins.
- **Post actions.** Each post has an action row at its end that is always
  visible: the reactions, "Add reaction", "Copy link", "More actions", and
  "Reply". "More actions" opens the full message menu. Posts have no hover
  action bar. "Reply" brings the composer into view, focuses it, and sets
  the post as the reply target. The "Post reply" button alone sends an
  ordinary reply to the topic.
- **Topic summary.** Below the opening post, a summary shows the creation
  date, the time of the last reply, the reply count, and up to six
  participant avatars. It uses only the thread summary of the root message.
- **Replies.** Replies follow oldest first. The post composer follows the last reply and scrolls with the page.
  It has no channel echo. The page does not follow new replies and has no
  jump-to-present action. A new reply shows below the last reply, and the
  viewport does not move.
- **Open position.** The first visit opens at the opening post. A later visit
  with unread replies from other members opens at the first unread reply. A
  later visit without them opens at the opening post. A message link or
  highlight opens at its message.
- **Post composer.** The new-topic page and the topic page use the post
  variant of the message composer. Enter adds a line. Cmd/Ctrl+Enter or the
  labeled button ("Create topic" or "Post reply") sends. A hint before the
  button shows the shortcut (⌘+Enter on Apple platforms, Ctrl+Enter
  elsewhere) when the composer is wide enough. The editor of a reply starts
  five lines high, the editor of a first post about eleven, and both grow with
  their content. The composer lines up with the posts of the reading column.
  The formatting toolbar is always visible. The send preference of the chat
  composer does not apply.
- **Title change.** The header title has an edit action when the viewer may
  change it: the root author within the edit window, or a member with
  `message.manage`. It opens a dialog with the title field, because the
  header has no room for a field and its errors at narrow widths. Enter
  saves, Escape or Cancel closes the dialog, and a validation or save error
  shows below the field.
- **Earlier messages.** A link or search result for a message outside a
  topic opens the chat timeline of the room (`?view=chat`), with a notice and
  the back arrow to the topics. The room has no other path to that timeline. The chat
  timeline does not accept new posts.
- **Settings.** A room manager can select Forum when they create a room or in
  the room settings. A confirmation dialog shows before an existing room
  becomes Forum. While the room is Forum, the settings show Threading Mode
  Required without a choice, with an explanation.

## Design Decisions

### 1. Forum is a Room Format that implies Required threading

**Decision:** Forum is a value of Room Format. The server enforces Threading
Mode Required for a Forum room in the room aggregate, in the same OCC attempt
and batch as the format change.
**Why:** A forum is a different organization of the same room resources.
Required threading already gives every root its own thread. One enforced rule
keeps older clients, bots, and replicas consistent.
**Tradeoff:** A change from Forum back to Chat keeps Required. A manager who
wants a different mode selects it in the same settings request or in a later
one. The server checks the mode against the new format, because one settings
request is one atomic command (FDR-019). This change is prospective: earlier
messages keep their threads.

### 2. Thread titles are encrypted room facts

**Decision:** A `ThreadTitleChangedEvent` on
`evt.room.{roomId}.thread_title_changed` stores each title. The server
encrypts the title with the message-body content key of the root author,
also when a manager sets the title. Projections keep only the stream
sequences of title facts, never the plaintext. A read loads the fact and
decrypts it.
**Why:** A title is message content. When the root author's keys are
crypto-shredded, the title becomes unreadable together with the root message
(ADR-007). The thread projection owns thread state, so the title belongs to
the room aggregate beside the other thread facts (ADR-038).
**Tradeoff:** A title read costs one event read and one decryption. Titles
are not part of the room timeline projection.

### 3. Replaced titles are erased

**Decision:** The durable job `thread_title_erasure` erases title facts that
a newer title replaced. When the root message is deleted, the job erases
all title facts of the thread.
**Why:** This mirrors the erasure of edited and deleted message bodies, so a
replaced title does not stay readable in the event log.
**Tradeoff:** Until the job runs, the old ciphertext stays in EVT. Reads use
only the current title.

### 4. Title changes follow the edit rights of the root message

**Decision:** The root author can change the title within the message edit
window. `message.manage` permits a change by other members and after the
window.
**Why:** The title is part of the topic that the root author wrote. The same
rule as for edits is easy to understand and needs no new permission.
**Tradeoff:** After 3 hours, only a manager can correct a title.

### 5. Live list changes wait for the reader

**Decision:** The topic list does not move rows while the reader looks at
them. It counts changed topics and shows them on request, or at once when
the top of the list is visible.
**Why:** Replies change the activity order often. Rows that move under the
pointer cause wrong clicks.
**Tradeoff:** A reply count or title in place can be newer than the row
order until the reader shows the changes.

### 6. Topics are threads at the thread URL

**Decision:** The topic page uses the thread URL and the thread timeline. The
frontend does not add a topic resource.
**Why:** Message links, notifications, My Threads, and unread state already
point at threads. They open the topic page without changes.
**Tradeoff:** Messages from before the change to Forum have no topic. They
stay reachable only through links and search.

### 7. Topic pages read like documents

**Decision:** The topic page lays out the thread timeline from the top, in a
reading column at the start of the pane, with the composer after the last post, and keeps the
viewport still when replies arrive. Messages show as flat posts with an
action row that is always visible. The composer uses its post variant on
forum pages.
**Why:** A forum reader reads a topic from its start and writes longer,
formatted replies. A bottom-anchored chat timeline and a chat composer that
sends on Enter work against both. A narrow column keeps long posts readable.
Visible actions make Reply easy to find, and a hover bar above the opening
post would cover the title.
**Tradeoff:** A reader at the end of a long topic scrolls to see a new reply.
Each post is taller than a chat message because of its action row. The chat
timeline and the chat composer stay as they are. The post variant ignores the
viewer's send preference.

### 8. Out of scope

- Title controls in Chat and Call rooms.
- Search for titles, titles in notifications and push, and the export and
  import of titles. Search, notifications, and push do not include titles.
- Sticky, closed, or locked topics, topic filters, and search inside one forum.

## Rolling Upgrades

An older replica does not know the Forum format. It shows a Forum room as
Chat. It does not check titles and does not reject channel echoes in a Forum
room. It ignores title facts. Run all replicas on a version with `forumRooms`
before members use Forum rooms.

## Permissions

| Action            | Requirement                                                                        |
| ----------------- | ---------------------------------------------------------------------------------- |
| Select Forum      | `room.manage` (FDR-019)                                                            |
| Start a topic     | Normal root posting rights (FDR-002)                                               |
| Change a title    | Root author within the edit window, or `message.manage`                            |
| List room threads | Room membership and `message.read`, or `message.read-interactions` for each thread |

## Related

- [FDR-002: Replies & Threads](FDR-002-replies-and-threads.md)
- [FDR-019: Room Lifecycle](FDR-019-room-lifecycle.md)
- [ADR-007: Per-user encryption with crypto-shredding](../adr/ADR-007-per-user-encryption-with-crypto-shredding.md)
- [ADR-038: Room-owned thread state](../adr/ADR-038-room-owned-thread-state.md)
- [ADR-123: Durable background jobs](../adr/ADR-123-durable-background-jobs.md)
