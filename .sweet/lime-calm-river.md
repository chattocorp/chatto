---
type: feature
---

Add the Forum room format to the server and the API. In a Forum room, each root message starts a thread with a title, and the room always uses the Required threading mode. Threads in all rooms can now have a title: set it with `thread_title` on `CreateMessage`, and change it with the new `ThreadService.UpdateThread`. The new `ThreadService.ListRoomThreads` lists the threads of a room. Servers advertise this as the `forumRooms` feature. The bundled app shows Forum rooms as chat rooms until the forum view is available.
