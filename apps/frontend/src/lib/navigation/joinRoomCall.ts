/**
 * Join actions for room calls. The call panel, the pulsing call icons, and the
 * "Join call" actions use them, so each one joins and reports a failure in the
 * same way.
 */

import { goto } from '$app/navigation';
import { RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';
import { conversationPath } from '$lib/navigation/conversationPath';
import { getRoomSidebarPresentation, type AppUiState } from '$lib/state/appUi.svelte';
import type { ServerScope } from '$lib/state/servers/scope.svelte';
import { serverUi } from '$lib/state/servers/serverUi';
import {
  getVoiceCallJoinErrorMessage,
  type CallJoinIntent
} from '$lib/state/servers/voiceCall.svelte';
import { toast } from '$lib/ui/toast';

type JoinScope = Pick<ServerScope, 'serverId' | 'store' | 'isCurrent'>;

/** Bound the wait for realtime admission after the room membership write. */
const ROOM_JOIN_CALL_TIMEOUT_MS = 5_000;

/**
 * Join or start a room call. Automatic joins keep the current call connected.
 * A failure shows a toast and removes the optimistic participant.
 */
export async function joinRoomCall(
  scope: JoinScope,
  roomId: string,
  livekitUrl: string,
  intent: CallJoinIntent = 'explicit'
): Promise<void> {
  try {
    const call = serverUi(scope.store).voiceCall;
    await call.join(livekitUrl, roomId, intent);
  } catch (err) {
    if (!scope.isCurrent()) return;
    scope.store.handleVoiceCallJoinFailed(roomId);
    toast.error(getVoiceCallJoinErrorMessage(err));
  }
}

/**
 * Join the active call of a room after a deliberate click on a call
 * indicator. This leaves a different call that the viewer is in (FDR-016).
 *
 * It does nothing when the room has no active call or the viewer does not
 * have `call.join`. Thus a click never starts a call, and the caller can show
 * the call panel as the fallback.
 */
export async function joinActiveRoomCall(scope: JoinScope, roomId: string): Promise<void> {
  const ui = serverUi(scope.store);
  const livekitUrl = scope.store.serverInfo.livekitUrl;
  if (!livekitUrl || !ui.activeCallRooms.has(roomId)) return;
  if (!ui.voiceCall.permissionsFor(roomId).join) return;
  await joinRoomCall(scope, roomId, livekitUrl);
}

/**
 * Open a room with its call panel and join the active call of the room. The
 * join starts in the same task as the click, before the navigation completes.
 */
export async function openAndJoinRoomCall(
  scope: JoinScope,
  appUi: Pick<AppUiState, 'requestRoomSidebarPanel'>,
  roomId: string
): Promise<void> {
  appUi.requestRoomSidebarPanel(scope.serverId, roomId, 'call', getRoomSidebarPresentation());
  const joined = joinActiveRoomCall(scope, roomId);
  await goto(conversationPath(scope.serverId, roomId, { store: scope.store }));
  await joined;
}

/**
 * Open a Call room after a deliberate selection. Connect if the member is
 * free and has permission. Direct links and restored navigation skip the join.
 */
export async function openCallRoom(scope: JoinScope, roomId: string): Promise<void> {
  const ui = serverUi(scope.store);
  const livekitUrl = scope.store.serverInfo.livekitUrl;
  const permissions = ui.voiceCall.permissionsFor(roomId);
  const canConnect =
    livekitUrl && permissions.join && (permissions.start || ui.activeCallRooms.has(roomId));
  const joining = canConnect ? joinRoomCall(scope, roomId, livekitUrl, 'automatic') : undefined;
  await goto(conversationPath(scope.serverId, roomId, { store: scope.store }));
  await joining;
}

/**
 * Connect after a deliberate room join. Room membership and active calls
 * can arrive in either order. The room visit owns this one attempt.
 */
export async function joinCallAfterRoomMembership(scope: JoinScope, roomId: string): Promise<void> {
  const { store } = scope;
  const livekitUrl = store.serverInfo.livekitUrl;
  if (!livekitUrl || !scope.isCurrent()) return;

  const ui = serverUi(store);
  const shouldJoin = await new Promise<boolean>((resolve) => {
    const unsubscribe = store.onUpdate(check);
    const timeout = setTimeout(() => finish(false), ROOM_JOIN_CALL_TIMEOUT_MS);
    check();

    function finish(join: boolean): void {
      clearTimeout(timeout);
      unsubscribe();
      resolve(join);
    }

    function check(): void {
      const room = store.projection.rooms.get(roomId);
      if (
        !scope.isCurrent() ||
        !ui.voiceCall.canAutoJoin ||
        (room?.room && room.room.format !== RoomFormat.CALL)
      ) {
        finish(false);
        return;
      }
      if (!room?.viewerState?.isMember) return;

      const permissions = ui.voiceCall.permissionsFor(roomId);
      if (!permissions.join) finish(false);
      else if (permissions.start || ui.activeCallRooms.has(roomId)) finish(true);
    }
  });
  if (shouldJoin && scope.isCurrent()) await joinRoomCall(scope, roomId, livekitUrl, 'automatic');
}
