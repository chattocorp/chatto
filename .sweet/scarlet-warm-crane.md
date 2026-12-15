---
type: upgrade
---

Rooms can now have the same name. The room ID identifies a room. Creating or renaming a room no longer fails when another room has the same name.

The `chatto operator room create` command no longer returns `ALREADY_EXISTS` for a name that exists. If an import script repeats a create request, find the room with `chatto operator room list --name` first, or send the same `operation_key` through the Operator API.
