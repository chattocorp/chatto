---
type: feature
---

The web app now keeps the user list of each server on your device and, after a start or a long disconnection, loads only the users that changed. Before, it loaded the complete list each time. The copy has public profiles only, and the app deletes it when you sign out or remove the server. Online status is now correct for every user after a reconnect. For API users: `UserService.SyncUsers` returns the users that changed after a cursor, and `UserService.ListPresences` returns the presence of every user who is not offline. `@chatto/client` hosts can supply device storage with the new `userDirectoryStorage` option.
