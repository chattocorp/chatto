import { expect, it } from 'vitest';
import { ModerationService } from '@chatto/api-types/api/v1/moderation_connect';
import {
  ReportActions,
  ReportDeleteMessageState,
  ReportDismissState,
  ReportRemoveFromRoomState,
  ReportDeactivateAccountState
} from '@chatto/api-types/api/v1/moderation_pb';
import { fakeServer, mockService } from '../../testing/fakeServer.js';
import {
  allowedReportActions,
  createMessageReportAPI,
  MessageReportAction
} from '../messageReports.js';

it('enables only explicit report decisions', () => {
  expect(allowedReportActions(undefined)).toEqual([]);
  const states = new ReportActions({
    dismiss: ReportDismissState.ALLOWED,
    deleteMessage: ReportDeleteMessageState.PERMISSION_DENIED,
    removeFromRoom: ReportRemoveFromRoomState.UNSPECIFIED,
    deactivateAccount: 999 as ReportDeactivateAccountState
  });
  expect(allowedReportActions(states)).toEqual([MessageReportAction.DISMISS]);
});

it('keeps action states and display identities on a private review', async () => {
  const service = mockService(ModerationService);
  service.listCases.mockResolvedValue({
    cases: [
      {
        id: 'entry',
        message: { author: { id: 'author', displayName: 'Alex', avatarUrl: '/avatar' } },
        revision: 'r',
        versions: [
          { id: 'one', content: { body: 'First' } },
          {
            id: 'two',
            content: { body: 'Second' },
            reports: [{ reporter: { id: 'reporter', deleted: true } }]
          }
        ],
        actions: { deleteMessage: ReportDeleteMessageState.MESSAGE_UNAVAILABLE }
      }
    ]
  });
  const api = createMessageReportAPI(
    fakeServer((router) => router.service(ModerationService, service))
  );
  const result = await api.list(0, new AbortController().signal);
  expect(result.entries[0]).toMatchObject({
    author: { id: 'author', displayName: 'Alex', avatarUrl: '/avatar' },
    revision: 'r',
    evidence: [
      { body: 'First', reports: [] },
      { body: 'Second', reports: [{ reporter: { id: 'reporter', deleted: true } }] }
    ],
    actions: { deleteMessage: ReportDeleteMessageState.MESSAGE_UNAVAILABLE }
  });
});

it.each(Object.values(MessageReportAction))(
  'sends one typed %s decision for the reviewed revision',
  async (action) => {
    const service = mockService(ModerationService);
    service.resolveCase.mockResolvedValue({});
    const api = createMessageReportAPI(
      fakeServer((router) => router.service(ModerationService, service))
    );
    await api.resolve('case', 'revision', action, 'reviewed');
    expect(service.resolveCase.mock.calls[0]?.[0]).toMatchObject({
      id: 'case',
      revision: 'revision',
      decision: { reason: 'reviewed', action: { case: action } }
    });
  }
);

it('keeps unreadable cases separate and allows only an explicit dismissal', async () => {
  const service = mockService(ModerationService);
  service.listCases.mockResolvedValue({
    cases: [
      { id: 'a', revision: 'r', actions: { dismiss: ReportDismissState.ALLOWED } },
      { id: 'b', revision: 's' }
    ]
  });
  const api = createMessageReportAPI(
    fakeServer((router) => router.service(ModerationService, service))
  );
  expect((await api.list(0, new AbortController().signal)).entries).toEqual([
    { id: 'a', revision: 'r', unreadable: true, dismissible: true },
    { id: 'b', revision: 's', unreadable: true, dismissible: false }
  ]);
});
