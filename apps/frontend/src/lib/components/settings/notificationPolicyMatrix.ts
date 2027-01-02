import type { RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';
import { RoomKind } from '@chatto/client/api/roomDirectory';
import {
  notificationPolicyScopeKey,
  type NotificationPolicyField,
  type NotificationPolicyScope
} from '@chatto/client/api/notifications';
import type { RoomsListGroup, RoomsListItem } from '$lib/state/servers/navigation';

export type NotificationPolicyColumn = {
  key: string;
  label: string;
  displayLabel: string;
  kind: 'server' | 'roomGroup' | 'room';
  roomKind: RoomKind | null;
  /**
   * True for a conversation: a private channel room without a room group
   * (ADR-134). Its root messages use the direct-message policy.
   */
  isConversation?: boolean;
  scope: NotificationPolicyScope;
  roomFormat?: RoomFormat;
};

/**
 * Build the policy axes from the current joined and invited navigation layout.
 * A room match keeps its group for inheritance context, while a group match
 * keeps all of its joined or invited rooms.
 */
export function notificationPolicyColumns(
  serverLabel: string,
  groups: RoomsListGroup[],
  rooms: RoomsListItem[],
  filter: string,
  nameOf: (room: RoomsListItem) => string = (room) => room.name
): NotificationPolicyColumn[] {
  const columns: NotificationPolicyColumn[] = [
    column({ kind: 'server' }, serverLabel, serverLabel)
  ];
  const query = filter.trim().toLocaleLowerCase();
  const channelColumn = (room: RoomsListItem): NotificationPolicyColumn => {
    const name = nameOf(room);
    return {
      ...column({ kind: 'room', id: room.id }, name, room.isPrivate ? name : `#${name}`, room.type),
      roomFormat: room.format,
      isConversation: room.isConversation ?? false
    };
  };
  const memberChannels = rooms.filter(
    (room) => (room.viewerIsMember || room.viewerInvitation) && room.type === RoomKind.CHANNEL
  );
  const memberDMs = rooms.filter((room) => room.viewerIsMember && room.type === RoomKind.DM);
  const roomsByID = new Map(memberChannels.map((room) => [room.id, room]));
  const groupedRoomIDs = new Set<string>();

  for (const group of groups) {
    const children = group.roomIds.flatMap((roomID) => {
      const room = roomsByID.get(roomID);
      return room ? [room] : [];
    });
    for (const room of children) groupedRoomIDs.add(room.id);

    const groupMatches = matches(group.name, query);
    const matchedChildren = query
      ? children.filter((room) => matches(nameOf(room), query))
      : children;
    if (query && !groupMatches && matchedChildren.length === 0) continue;

    columns.push(column({ kind: 'roomGroup', id: group.id }, group.name, group.name));
    for (const room of groupMatches ? children : matchedChildren) columns.push(channelColumn(room));
  }

  for (const room of memberChannels) {
    if (groupedRoomIDs.has(room.id) || !matches(nameOf(room), query)) continue;
    columns.push(channelColumn(room));
  }
  for (const room of memberDMs) {
    if (!matches(room.name, query)) continue;
    columns.push(column({ kind: 'room', id: room.id }, room.name, room.name, room.type));
  }

  return columns;
}

function matches(label: string, query: string): boolean {
  return query.length === 0 || label.toLocaleLowerCase().includes(query);
}

function column(
  scope: NotificationPolicyScope,
  label: string,
  displayLabel: string,
  roomKind: RoomKind | null = null
): NotificationPolicyColumn {
  return {
    key: notificationPolicyScopeKey(scope),
    label,
    displayLabel,
    kind: scope.kind,
    roomKind,
    scope
  };
}

/**
 * Direct-message activity has server and per-DM controls. Root messages in a
 * conversation (ADR-134) also use the direct-message policy, but calls stay
 * room activity. Conversations have no invitations. Root room messages have
 * server, group, and channel-room controls. Inapplicable cells cannot produce
 * the corresponding signal.
 */
export function notificationPolicyCellApplicable(
  field: NotificationPolicyField,
  column: NotificationPolicyColumn
): boolean {
  if (field === 'directMessages') {
    return column.kind === 'server' || column.roomKind === RoomKind.DM || !!column.isConversation;
  }
  if (field === 'directCalls') {
    return column.kind === 'server' || column.roomKind === RoomKind.DM;
  }
  if (field === 'roomMessages' || field === 'roomInvitations') {
    return (
      column.kind === 'server' ||
      column.kind === 'roomGroup' ||
      (column.roomKind === RoomKind.CHANNEL && !column.isConversation)
    );
  }
  if (field === 'roomCalls') {
    return (
      column.kind === 'server' ||
      column.kind === 'roomGroup' ||
      column.roomKind === RoomKind.CHANNEL
    );
  }
  return true;
}
