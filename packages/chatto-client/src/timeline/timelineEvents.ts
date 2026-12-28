import type { LinkPreviewView } from './linkPreviews.js';
import type { MessageAttachmentView } from './messageAttachments.js';
import type { ReactionSummaryView } from './reactions.js';
import type { UserAvatarUserView } from './users.js';
import type { RoomThreadingMode } from '../util/roomThreading.js';

/**
 * Renderable durable events returned by the room and thread timeline APIs.
 * These names intentionally match the generated RoomTimelineEvent oneof cases.
 */
export const TimelineEventKind = {
  CallEnded: 'callEnded',
  CallStarted: 'callStarted',
  MessagePosted: 'messagePosted',
  RoomArchived: 'roomArchived',
  RoomCreated: 'roomCreated',
  RoomInvitationCreated: 'roomInvitationCreated',
  RoomDeleted: 'roomDeleted',
  RoomThreadingModeChanged: 'roomThreadingModeChanged',
  RoomUnarchived: 'roomUnarchived',
  RoomUpdated: 'roomUpdated',
  UserJoinedRoom: 'userJoinedRoom',
  UserLeftRoom: 'userLeftRoom'
} as const;

export type TimelineEventKind = (typeof TimelineEventKind)[keyof typeof TimelineEventKind];

export type MessagePostedPayload = {
  kind: typeof TimelineEventKind.MessagePosted;
  roomId: string;
  body: string | null;
  attachments: MessageAttachmentView[];
  linkPreview?: LinkPreviewView | null;
  reactions: ReactionSummaryView[];
  contentVersion?: string;
  updatedAt?: string | null;
  inReplyTo?: string | null;
  threadRootEventId?: string | null;
  echoOfEventId?: string | null;
  echoFromThreadRootEventId?: string | null;
  channelEchoEventId?: string | null;
  deletedAt?: string | null;
  pinned?: boolean;
  /** Fetch the current viewer-specific document separately. */
  hasUI?: boolean;
  threadExists?: boolean;
  /** Server-resolved reply authority for this message's canonical thread. */
  canReplyInThread?: boolean;
  /** A missing decision uses the room grant. Explicit denials take precedence. */
  canManageMessage?: boolean;
  canReact?: boolean;
  /** Authoritative viewer deadline in the canonical thread; null means ready. */
  threadSlowModeNextPostAt?: string | null;
  replyCount: number;
  lastReplyAt?: string | null;
  /** Number of distinct current reply authors, excluding erased users. */
  threadParticipantCount?: number;
  /** Reply-author preview; the root author is first only if they replied. */
  threadParticipants: UserAvatarUserView[];
  viewerIsFollowingThread?: boolean | null;
  viewerHasUnreadThread?: boolean | null;
};

export type TimelineEventPayload =
  | MessagePostedPayload
  | { kind: typeof TimelineEventKind.CallEnded; roomId: string; callId: string }
  | { kind: typeof TimelineEventKind.CallStarted; roomId: string; callId: string }
  | { kind: typeof TimelineEventKind.RoomArchived; roomId: string }
  | { kind: typeof TimelineEventKind.RoomCreated; roomId: string }
  | { kind: typeof TimelineEventKind.RoomDeleted; roomId: string }
  | {
      kind: typeof TimelineEventKind.RoomThreadingModeChanged;
      roomId: string;
      threadingMode: RoomThreadingMode;
    }
  | { kind: typeof TimelineEventKind.RoomUnarchived; roomId: string }
  | { kind: typeof TimelineEventKind.RoomUpdated; roomId: string }
  | {
      kind: typeof TimelineEventKind.RoomInvitationCreated;
      roomId: string;
      /** A missing or deleted recipient hides this activity. */
      recipient: UserAvatarUserView | null;
    }
  | {
      kind: typeof TimelineEventKind.UserJoinedRoom;
      roomId: string;
      /** Null for an unavailable profile. Omitted for an unattributed join. */
      addedBy?: UserAvatarUserView | null;
    }
  | {
      kind: typeof TimelineEventKind.UserLeftRoom;
      roomId: string;
      /** The conversation member who removed the actor. Null if the profile
       * is unavailable. Omitted when the server does not attribute the leave. */
      removedBy?: UserAvatarUserView | null;
    };

export type TimelineEventView = {
  id: string;
  createdAt: string;
  actorId?: string | null;
  actor?: UserAvatarUserView | null;
  /** Missing realtime author data is not evidence of account deletion.
   * Omitted after hydration; `deleted` also marks accounts scrubbed during a read.
   */
  actorResolution?: 'loading' | 'deleted';
  event: TimelineEventPayload;
};

export function timelineEventKind(
  event: TimelineEventPayload | object | null | undefined
): TimelineEventKind | null {
  if (!event) return null;
  const kind = (event as { kind?: unknown }).kind;
  return typeof kind === 'string' &&
    Object.values(TimelineEventKind).includes(kind as TimelineEventKind)
    ? (kind as TimelineEventKind)
    : null;
}

export function isMessagePostedEvent(
  event: TimelineEventPayload | object | null | undefined
): event is MessagePostedPayload {
  return timelineEventKind(event) === TimelineEventKind.MessagePosted;
}
