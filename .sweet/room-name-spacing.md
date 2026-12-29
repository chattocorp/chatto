---
type: feature
---

Rooms can share a name. When you create or rename a room, Chatto warns you if another visible room in the same group has that name. You can still continue. Chatto replaces consecutive spaces with one space. Existing names stay unchanged.

Scripts must use room IDs to distinguish rooms. Repeating a create request with the same name can create another room. Reuse the progress journal when you resume an archive import.

The Slack importer now retries room creation with a saved operation key. If an older journal has an unfinished room creation without a key, verify the destination room ID and use `--reconcile` before resuming.
