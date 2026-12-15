---
type: upgrade
---

Rooms can now have the same name. The room ID identifies a room. Creating or renaming a room no longer fails when another room has the same name.

After this upgrade, you cannot go back to an earlier version while two rooms have the same name. The `chatto operator room create` command no longer returns `ALREADY_EXISTS` for a name that exists. If an import script uses this to repeat safely, find existing rooms with `chatto operator room list --name` first.
