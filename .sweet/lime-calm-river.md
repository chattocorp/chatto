---
type: feature
---

Add the Forum room format to the server and the API. In a Forum room, each root message starts a thread with a title, and the room always uses the Required threading mode. Threads in all rooms can now have a title: set it with `thread_title` on `CreateMessage`, and change it with the new `ThreadService.UpdateThread`. The new `ThreadService.ListRoomThreads` lists the threads of a room. Servers advertise this as the `forumRooms` feature. In the app, a Forum room shows a list of topics. A topic opens in the thread pane beside or over the list, and members read and reply in it as in a chat thread. Members start new topics with a title in a composer where Enter adds a line, and can change a title while they can edit the opening post. Room managers can select Forum when they create a room or in the room settings.
