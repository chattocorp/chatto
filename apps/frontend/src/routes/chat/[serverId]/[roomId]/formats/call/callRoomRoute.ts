import { RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';

/** URL `view` value that keeps the timeline visible in a Call room. */
export type CallRoomChatView = 'chat' | undefined;

/** Call-room presentation rules for the current room route. See FDR-016. */
export type CallRoomRoute = {
  /** The room uses the Call format and the viewer can join its call. */
  isCallRoom: boolean;
  /** `'chat'` when the viewer dismissed the default wide call on this visit. */
  chatView: CallRoomChatView;
  /** The call pane opens wide and hides the timeline. */
  defaultToWideCall: boolean;
};

/**
 * Resolve how a room route presents a Call room.
 *
 * A Call room opens the wide call pane unless the route targets a thread,
 * a message, or a highlight, a member profile is open, or the URL carries
 * `view=chat`. Other formats, servers without LiveKit, and non-members get
 * the plain chat presentation.
 */
export function callRoomRoute({
  format,
  callsAvailable,
  isMember,
  viewParam,
  hasRouteTarget,
  hasOpenProfile
}: {
  format: RoomFormat | undefined;
  callsAvailable: boolean;
  isMember: boolean;
  viewParam: string | null;
  /** A thread, message, or highlight that the route must show in the timeline. */
  hasRouteTarget: boolean;
  hasOpenProfile: boolean;
}): CallRoomRoute {
  const isCallRoom = format === RoomFormat.CALL && callsAvailable && isMember;
  const chatView: CallRoomChatView = isCallRoom && viewParam === 'chat' ? 'chat' : undefined;
  return {
    isCallRoom,
    chatView,
    defaultToWideCall: isCallRoom && !chatView && !hasRouteTarget && !hasOpenProfile
  };
}

/**
 * The `view` value for a route back into a Call room's conversation. A room
 * timeline target keeps the timeline visible. A thread target keeps the
 * current choice.
 */
export function callRoomConversationView(
  route: CallRoomRoute,
  targetThreadId: string | undefined
): CallRoomChatView {
  return route.isCallRoom && !targetThreadId ? 'chat' : route.chatView;
}
