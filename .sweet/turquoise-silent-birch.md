---
type: fix
---

“Mark as read” on a room now includes its threads. If you gain access to a thread later, earlier replies are already marked as read. On a server, one request marks all existing messages in rooms, direct messages and threads as read, including messages you can see only later. The server action is disabled until the server reports support for it.

Reactions no longer add an unread dot. Reaction notifications stay unread when you read a message or mark a thread, room, or server as read. Open the notification or mark it as read separately. If you selected only an unread dot for reactions, that setting now acts as Off.

When several messages arrive together in an open room or thread, the web app sends fewer requests to mark them as read. It sends the first request immediately and keeps only the newest visible message for the next one.
