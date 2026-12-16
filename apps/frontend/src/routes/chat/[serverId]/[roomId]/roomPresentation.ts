import { RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';
import type { DMData, RoomData } from '$lib/hooks/useRoomData.svelte';
import {
  buildDirectMessagePresentation,
  type DirectMessageLabels
} from '@chatto/client/timeline/users';

export type RoomPresentation = {
  title: string;
  description: string | undefined;
  pageTitle: string;
};

export function buildRoomPresentation({
  roomData,
  roomName,
  isDM,
  dmData,
  directMessageLabel,
  participantLabels,
  getDisplayName
}: {
  roomData: RoomData | null | undefined;
  /** The label of a channel room for the viewer; see `roomNameById`. */
  roomName: string;
  isDM: boolean;
  dmData: DMData | null;
  directMessageLabel: string;
  participantLabels: DirectMessageLabels;
  getDisplayName: (userId: string, fallback: string) => string;
}): RoomPresentation {
  if (!roomData) {
    return { title: '', description: undefined, pageTitle: '' };
  }

  if (!isDM) {
    const { isPrivate, format } = roomData.room;
    const name = roomName;
    const showHash = !isPrivate && format !== RoomFormat.CALL;
    const title = showHash ? `# ${name}` : name;
    const description = roomData.room.description?.trim() || undefined;
    const pageTitle = showHash ? `#${name}` : name;
    return { title, description, pageTitle };
  }

  const participants = dmData?.participants ?? [];
  let title = directMessageLabel;
  if (participants.length > 0) {
    title = buildDirectMessagePresentation(
      participants,
      dmData?.currentUserId,
      participantLabels,
      getDisplayName
    ).label;
  }

  return { title, description: undefined, pageTitle: title };
}
