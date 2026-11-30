---
type: fix
---

An account deletion no longer disconnects every user of the server. Before, each deletion closed all realtime connections, and every client loaded its state again. Now clients remove the deleted user's messages, files, and profile when the server reports the deletion. An app that is not updated keeps messages of the deleted user that it already shows until it loads the room again.
