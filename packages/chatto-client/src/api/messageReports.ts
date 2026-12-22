/** Private message reports. Keep evidence scoped to the current review. */
import { ModerationService } from '@chatto/api-types/api/v1/moderation_connect';
import type { User } from '@chatto/api-types/api/v1/users_pb';
import { mapUserSummary, mapUserPresenceView } from './userSummary.js';
import {
  type ModerationDecision,
  MessageReportCategory,
  type ReportActions,
  ReportDismissState,
  ReportDeleteMessageState,
  ReportRemoveFromRoomState,
  ReportDeactivateAccountState
} from '@chatto/api-types/api/v1/moderation_pb';
import { createChattoClient, type ConnectAPIConfig } from './connect.js';

export { MessageReportCategory };

export const MessageReportAction = {
  DISMISS: 'dismiss',
  DELETE_MESSAGE: 'deleteMessage',
  REMOVE_FROM_ROOM: 'removeFromRoom',
  DEACTIVATE_ACCOUNT: 'deactivateAccount'
} as const satisfies Record<string, ModerationDecision['action']['case']>;
export type MessageReportAction = (typeof MessageReportAction)[keyof typeof MessageReportAction];

/** Keep blocked states available to clients. Only explicit grants enable a decision. */
export function allowedReportActions(states: ReportActions | undefined): MessageReportAction[] {
  const actions: MessageReportAction[] = [];
  if (states?.dismiss === ReportDismissState.ALLOWED) actions.push(MessageReportAction.DISMISS);
  if (states?.deleteMessage === ReportDeleteMessageState.ALLOWED)
    actions.push(MessageReportAction.DELETE_MESSAGE);
  if (states?.removeFromRoom === ReportRemoveFromRoomState.ALLOWED)
    actions.push(MessageReportAction.REMOVE_FROM_ROOM);
  if (states?.deactivateAccount === ReportDeactivateAccountState.ALLOWED)
    actions.push(MessageReportAction.DEACTIVATE_ACCOUNT);
  return actions;
}

function reportIdentity(user: User | undefined) {
  if (!user) throw new Error('Missing report identity');
  return { ...mapUserSummary(user), ...mapUserPresenceView(user) };
}

/** Submit a report, or review open entries in privileged mode. */
export function createMessageReportAPI(config: ConnectAPIConfig) {
  const client = createChattoClient(ModerationService, config);
  return {
    async report(
      roomId: string,
      eventId: string,
      contentVersion: string,
      category: MessageReportCategory,
      note: string
    ) {
      await client.reportMessage({ roomId, eventId, contentVersion, category, note });
    },
    async list(offset: number, signal: AbortSignal) {
      const result = await client.listCases({ page: { offset, limit: 20 } }, { signal });
      return {
        total: Number(result.page?.totalCount ?? 0),
        more: result.page?.hasMore,
        entries: result.cases.map((item) => {
          const e = item.message;
          if (!e)
            return {
              id: item.id,
              revision: item.revision,
              unreadable: true as const,
              dismissible: item.actions?.dismiss === ReportDismissState.ALLOWED
            };
          return {
            unreadable: false as const,
            id: item.id,
            revision: item.revision,
            author: reportIdentity(e.author),
            room: e.roomName,
            contextRoomId: e.contextRoomId,
            dm: e.directMessage,
            eventId: e.eventId,
            thread: e.threadRootEventId,
            posted: e.postedAt?.toDate().toISOString(),
            actions: item.actions,
            evidence: item.versions.map((snapshot) => ({
              id: snapshot.id,
              body: snapshot.content?.body ?? '',
              unavailable: !snapshot.content,
              edited: snapshot.editedAt?.toDate().toISOString(),
              files: (snapshot.content?.attachments ?? []).map(({ name, size, description }) => ({
                name,
                size,
                description
              })),
              reports: snapshot.reports.map((r) => ({
                reporter: reportIdentity(r.reporter),
                note: r.note,
                category: r.category,
                time: r.reportedAt?.toDate().toISOString()
              }))
            }))
          };
        })
      };
    },
    async resolve(id: string, revision: string, action: MessageReportAction, reason: string) {
      await client.resolveCase({
        id,
        revision,
        decision: { reason, action: { case: action, value: {} } }
      });
    },
    /** Download one evidence file without exposing a public URL. */
    async attachment(
      id: string,
      versionId: string,
      index: number,
      size: bigint,
      signal: AbortSignal
    ) {
      const parts: ArrayBuffer[] = [];
      let received = 0n;
      for await (const { data } of client.getEvidenceAttachment(
        { id, versionId, index },
        { signal }
      )) {
        received += BigInt(data.length);
        if (received > size) throw new Error('Invalid attachment size');
        parts.push(data.slice().buffer);
      }
      if (received !== size) throw new Error('Incomplete attachment');
      return new Blob(parts, { type: 'application/octet-stream' });
    }
  };
}

export type ReportCaseView = Extract<
  Awaited<ReturnType<ReturnType<typeof createMessageReportAPI>['list']>>['entries'][number],
  { unreadable: false }
>;
