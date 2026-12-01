/**
 * Join actions for room calls. The call panel, the pulsing call icons, and the
 * "Join call" actions use them, so each one joins and reports a failure in the
 * same way.
 */

import { goto } from '$app/navigation';
import { conversationPath } from '$lib/navigation/conversationPath';
import { getRoomSidebarPresentation, type AppUiState } from '$lib/state/appUi.svelte';
import type { ServerScope } from '$lib/state/server/scope.svelte';
import { serverUi } from '$lib/state/server/serverUi';
import { getVoiceCallJoinErrorMessage } from '$lib/state/server/voiceCall.svelte';
import { toast } from '$lib/ui/toast';

type JoinScope = Pick<ServerScope, 'serverId' | 'store' | 'isCurrent'>;

/**
 * Join the call of a room, or start it when the room has none. A failure
 * shows a toast and removes the optimistic participant. This function does
 * not reject.
 */
export async function joinRoomCall(
  scope: JoinScope,
  roomId: string,
  livekitUrl: string
): Promise<void> {
  try {
    await serverUi(scope.store).voiceCall.join(livekitUrl, roomId);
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
