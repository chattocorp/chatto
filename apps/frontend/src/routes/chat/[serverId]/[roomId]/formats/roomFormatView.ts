import { RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';

/**
 * The main view that a room renders inside the room shell.
 *
 * Several room formats can share one view. Chat and Call rooms both use the
 * chat view: a Call room only changes the call pane defaults, which
 * `formats/call/` owns.
 */
export type RoomFormatView = 'chat';

/**
 * Select the main view for a room format. DMs and servers that do not report
 * a format use the chat view. Formats that share a view keep their timeline
 * mounted when the user switches between such rooms.
 */
export function roomFormatView(format: RoomFormat | undefined): RoomFormatView {
  switch (format) {
    case RoomFormat.CALL:
    case RoomFormat.CHAT:
    // The forum view is not available yet; a Forum room shows its threads in
    // the chat view.
    case RoomFormat.FORUM:
    case RoomFormat.UNSPECIFIED:
    case undefined:
      return 'chat';
  }
}
