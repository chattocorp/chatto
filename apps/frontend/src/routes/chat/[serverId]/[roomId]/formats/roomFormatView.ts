import { RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';

/**
 * The main view that a room renders inside the room shell.
 *
 * Several room formats can share one view. Chat and Call rooms both use the
 * chat view: a Call room only changes the call pane defaults, which
 * `formats/call/` owns. Forum rooms use the forum view: a topic list, topic
 * pages, and the new-topic page.
 */
export type RoomFormatView = 'chat' | 'forum';

/**
 * Select the main view for a room format. DMs and servers that do not report
 * a format use the chat view. Formats that share a view keep their timeline
 * mounted when the user switches between such rooms.
 *
 * A Forum room uses the forum view only when the server supports Forum rooms.
 * The URL `view=chat` shows its chat timeline, which holds the messages from
 * before the room became a Forum room (FDR-070).
 */
export function roomFormatView(
  format: RoomFormat | undefined,
  {
    forumAvailable = false,
    viewParam = null
  }: { forumAvailable?: boolean; viewParam?: string | null } = {}
): RoomFormatView {
  switch (format) {
    case RoomFormat.FORUM:
      return forumAvailable && viewParam !== 'chat' ? 'forum' : 'chat';
    case RoomFormat.CALL:
    case RoomFormat.CHAT:
    case RoomFormat.UNSPECIFIED:
    case undefined:
      return 'chat';
  }
}

/** True when a room shows the Forum format: it has the format and the server supports it. */
export function isForumRoom(format: RoomFormat | undefined, forumAvailable: boolean): boolean {
  return format === RoomFormat.FORUM && forumAvailable;
}
