import { EditorView } from '@codemirror/view';
import '../../../app.css';
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { cdp, page, userEvent } from 'vitest/browser';
import type {} from '@vitest/browser-playwright';
import { render } from 'vitest-browser-svelte';
import { createRawSnippet, flushSync, tick, type ComponentProps } from 'svelte';
import { loadEditor } from './loadEditor';
import { SvelteMap } from 'svelte/reactivity';
import MessageComposer, { type MessageComposerApi } from './MessageComposer.svelte';
import ReplyFocusTestHarness from './ReplyFocusTestHarness.svelte';
import { q } from '$lib/test-utils';
import { createTestServerScope, type TestServerScope } from '$lib/test-utils/serverScope.svelte';
import { getToasts, toast } from '$lib/ui/toast';
import type { RoomMember } from '$lib/state/room';
import { EditState, ReplyState, QuoteInsertionState } from '$lib/state/room/composerContext.svelte';
import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';

import { TimelineEventKind } from '@chatto/client/timeline/timelineEvents';
import { renderMarkdown } from '$lib/markdown';
import type { CreateMessageInput } from '@chatto/client/api/messages';
import { MentionRolesStore } from '@chatto/client/server/mentionRoles';
import { Code, ConnectError } from '@chatto/client/api/connect';
import { userPreferences } from '$lib/state/userPreferences.svelte';
import { serverRegistry } from '$lib/client';
import { RoomKind } from '@chatto/client/api/roomDirectory';

async function expectAccentColour(button: HTMLElement) {
  const reference = document.createElement('span');
  reference.style.color = 'var(--color-action)';
  button.parentElement!.append(reference);
  await expect.poll(() => getComputedStyle(button).color).toBe(getComputedStyle(reference).color);
  reference.remove();
}

function postedMessageEvent(
  id = 'msg_123',
  roomId = 'room_456',
  threadRootEventId: string | null = null
) {
  return {
    id,
    createdAt: '2026-06-17T10:47:00Z',
    actorId: 'test-user',
    actor: null,
    event: {
      kind: TimelineEventKind.MessagePosted,
      roomId,
      body: 'hello world',
      attachments: [],
      linkPreview: null,
      reactions: [],
      updatedAt: null,
      inReplyTo: null,
      threadRootEventId,
      echoOfEventId: null,
      echoFromThreadRootEventId: null,
      channelEchoEventId: null,
      replyCount: 0,
      lastReplyAt: null,
      threadParticipants: [],
      viewerIsFollowingThread: true
    }
  };
}

const mutationData = { createMessage: postedMessageEvent() };
const updateMutationData = { updateMessage: true };
const prepareFilesMock = vi.hoisted(() => vi.fn());
const mutationMock = vi.hoisted(() => vi.fn());
const createMessageConnectMock = vi.hoisted(() => vi.fn());
const updateMessageConnectMock = vi.hoisted(() => vi.fn());
const fetchLinkPreviewConnectMock = vi.hoisted(() => vi.fn());
const listRolesConnectMock = vi.hoisted(() => vi.fn());
const mentionSearchMock = vi.hoisted(() => vi.fn(async () => [] as RoomMember[]));
const roomStateMock = vi.hoisted(() => ({
  focus: undefined as (() => void) | undefined,
  members: [] as RoomMember[],
  editState: {
    eventId: null as string | null,
    originalBody: '',
    threadRootEventId: null as string | null,
    channelEchoEventId: null as string | null,
    canAddChannelEcho: false,
    canRemoveChannelEcho: false,
    startEdit: vi.fn(),
    cancelEdit: vi.fn()
  },
  /** Reactive edit state for tests that depend on edit transitions re-running effects. */
  reactiveEditState: null as EditState | null,
  /** Real reply state; the composer reads the reply target from context. */
  replyState: null as ReplyState | null,
  quoteInsertionState: null! as QuoteInsertionState,
  lastEditableMessage: {
    getLastEditableMessage: vi.fn(() => null as { eventId: string; body: string } | null),
    setFinder: vi.fn()
  },
  scrollState: {
    requestScrollToBottom: vi.fn()
  }
}));

// Mock instance state
let mentionRolesStore = new MentionRolesStore({ listRoles: listRolesConnectMock });
// Match the connection getter's reactive counter, including changes below its threshold.
const connectionAttempts = new SvelteMap([['failed', 0]]);
const roomUnread = { setRoomUnread: vi.fn() };
let server: TestServerScope;

vi.mock(
  '$lib/state/servers/scope.svelte',
  async () => (await import('$lib/test-utils/serverScope.svelte')).serverScopeModule
);

vi.mock('@chatto/client/api/messages', () => ({
  createMessageAPI: () => ({
    createMessage: createMessageConnectMock,
    prepareMessage: (input: import('@chatto/client/api/messages').CreateMessageInput) => ({
      idempotencyKey: 'test-key',
      send: () => createMessageConnectMock(input)
    }),
    updateMessage: updateMessageConnectMock
  })
}));

vi.mock('@chatto/client/api/linkPreviews', () => ({
  createLinkPreviewAPI: () => ({
    fetchLinkPreview: fetchLinkPreviewConnectMock
  })
}));

vi.mock('@chatto/client/api/roles', () => ({
  createRoleAPI: () => ({
    listRoles: listRolesConnectMock
  })
}));

vi.mock('$lib/attachments/prepareFiles', () => ({
  prepareFiles: prepareFilesMock
}));

vi.mock('$lib/state/room', () => ({
  MessagesStore: class {},
  RoomFilesStore: class {},
  RoomPinsStore: class {},
  RoomMembersStore: class {},
  getRoomMembers: () => roomStateMock.members,
  useRoomPermissions: () => () => ({ canPostMessage: true, canPostInThread: true }),
  useRoomMembersStore: () => () => ({
    get members() {
      return roomStateMock.members;
    },
    searchMembers: mentionSearchMock
  }),
  getComposerContext: () => ({
    get focus() {
      return roomStateMock.focus;
    },
    set focus(value) {
      roomStateMock.focus = value;
    },
    editState: roomStateMock.reactiveEditState ?? roomStateMock.editState,
    replyState: roomStateMock.replyState,
    quoteInsertionState: roomStateMock.quoteInsertionState,
    lastEditableMessage: roomStateMock.lastEditableMessage,
    scrollState: roomStateMock.scrollState
  })
}));

type MessageComposerProps = ComponentProps<typeof MessageComposer>;

async function renderMessageComposer(
  props: Partial<MessageComposerProps> & { roomId: string },
  options: { exactRoomId?: boolean } = {}
) {
  const roomId = options.exactRoomId ? props.roomId : `${props.roomId}-${renderId++}`;
  return {
    ...(await render(MessageComposer, {
      props: { ...props, roomId }
    })),
    roomId
  };
}

let renderId = 0;

function selectFiles(input: HTMLInputElement, files: File[]) {
  Object.defineProperty(input, 'files', {
    value: Object.assign(files, {
      item: (index: number) => files[index] ?? null
    }),
    configurable: true
  });
  input.dispatchEvent(new Event('change', { bubbles: true }));
}

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

function imageFile(name = 'paste.png'): File {
  return new File([new Uint8Array([1, 2, 3])], name, { type: 'image/png' });
}

let deactivatedMentionUserId = $state('');

function roomMember(login: string, displayName = login): RoomMember {
  return {
    id: `user_${login}`,
    login,
    displayName,
    avatarUrl: null,
    presenceStatus: PresenceStatus.OFFLINE
  };
}

function pasteFile(target: HTMLElement, file: File) {
  const dataTransfer = new DataTransfer();
  dataTransfer.items.add(file);
  target.dispatchEvent(
    new ClipboardEvent('paste', {
      bubbles: true,
      cancelable: true,
      clipboardData: dataTransfer
    })
  );
}

function pasteText(target: HTMLElement, text: string, html?: string) {
  const dataTransfer = new DataTransfer();
  dataTransfer.setData('text/plain', text);
  if (html !== undefined) dataTransfer.setData('text/html', html);
  target.dispatchEvent(
    new ClipboardEvent('paste', {
      bubbles: true,
      cancelable: true,
      clipboardData: dataTransfer
    })
  );
}

async function findEditor(container: Element, testid = 'message-input'): Promise<HTMLElement> {
  await vi.waitFor(() => expect(q(container, `[data-testid="${testid}"]`)).toBeTruthy(), {
    timeout: 5000
  });
  // A cached editor mounts synchronously, before its scheduled autofocus completes.
  await settleEditorFocus();
  return q(container, `[data-testid="${testid}"]`)!;
}

async function typeInEditor(editor: HTMLElement, text: string) {
  editor.focus();
  document.execCommand('selectAll');
  document.execCommand('insertText', false, text);
  await vi.waitFor(() => expect(editor.textContent).toBe(text));
}

async function typeEditorKeys(editor: HTMLElement, text: string) {
  editor.focus();
  document.execCommand('selectAll');
  document.execCommand('delete');
  await userEvent.type(editor, text);
  await tick();
}

async function typeEditorLiteralText(editor: HTMLElement, text: string) {
  editor.focus();
  document.execCommand('selectAll');
  document.execCommand('delete');
  for (const char of text) {
    document.execCommand('insertText', false, char);
    await tick();
  }
}

async function insertEditorLiteralText(editor: HTMLElement, text: string) {
  editor.focus();
  for (const char of text) {
    document.execCommand('insertText', false, char);
    await tick();
  }
}

/**
 * Place the DOM caret at the end of the editor. It first settles pending
 * editor focus commands, such as the `focus('end')` that seeding an edit
 * schedules. Otherwise, such a command can move the caret after this helper
 * runs.
 */
async function placeCaretAtEditorEnd(editor: HTMLElement) {
  await settleEditorFocus();
  editor.focus();
  const selection = window.getSelection();
  const range = document.createRange();
  range.selectNodeContents(editor);
  range.collapse(false);
  selection?.removeAllRanges();
  selection?.addRange(range);
  await tick();
}

async function selectEditorContents(editor: HTMLElement) {
  editor.focus();
  const selection = window.getSelection();
  const range = document.createRange();
  range.selectNodeContents(editor);
  selection?.removeAllRanges();
  selection?.addRange(range);
  document.dispatchEvent(new Event('selectionchange'));
  await tick();
}

/** Flush editor focus commands, which TipTap applies on the next animation frame. */
async function settleEditorFocus() {
  await tick();
  await new Promise<void>((resolve) =>
    requestAnimationFrame(() => requestAnimationFrame(() => resolve()))
  );
}

async function pressEditorKey(
  editor: HTMLElement,
  key: string,
  options: {
    ctrlKey?: boolean;
    metaKey?: boolean;
    shiftKey?: boolean;
    isComposing?: boolean;
  } = {}
) {
  editor.dispatchEvent(
    new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true, ...options })
  );
  await tick();
}

function mockTouchPrimaryPointer() {
  vi.spyOn(window, 'matchMedia').mockImplementation(
    (query): MediaQueryList =>
      ({
        matches: query === '(pointer: coarse)',
        media: query,
        onchange: null,
        addListener: vi.fn(),
        removeListener: vi.fn(),
        addEventListener: vi.fn(),
        removeEventListener: vi.fn(),
        dispatchEvent: vi.fn(() => false)
      }) as MediaQueryList
  );
}

async function changeSelectValue(select: HTMLSelectElement, value: string) {
  select.value = value;
  select.dispatchEvent(new Event('change', { bubbles: true }));
  await tick();
}

async function changeInputValue(input: HTMLInputElement | HTMLTextAreaElement, value: string) {
  input.value = value;
  input.dispatchEvent(new InputEvent('input', { bubbles: true, inputType: 'insertText' }));
  input.dispatchEvent(new FocusEvent('blur', { bubbles: true }));
  await tick();
}

function selectFirstAttachment(input: HTMLInputElement, file = imageFile()) {
  selectFiles(input, [file]);
  return file;
}

async function openFormattingShelf(container: HTMLElement) {
  const toggle = q(container, 'button[aria-label="Formatting options"]') as HTMLButtonElement;
  if (toggle.getAttribute('aria-expanded') !== 'true') await userEvent.click(toggle);
  await vi.waitFor(() =>
    expect(q(container, '[data-testid="composer-formatting-shelf"]')).toBeTruthy()
  );
}

/** The fixture's plain server info, whose runtime settings the tests change. */
function testServerInfo(): { videoProcessingEnabled: boolean; maxUploadSize: number } {
  return server.scope.store.serverInfo as unknown as {
    videoProcessingEnabled: boolean;
    maxUploadSize: number;
  };
}

describe('MessageComposer', () => {
  beforeEach(() => {
    connectionAttempts.set('failed', 0);
    server = createTestServerScope({
      serverId: 'test-instance',
      viewer: { id: 'test-user', login: 'testuser' },
      serverInfo: {
        videoProcessingEnabled: false,
        maxUploadSize: 25 * 1024 * 1024,
        maxVideoUploadSize: 25 * 1024 * 1024
      },
      store: {
        roomUnread,
        roomList: { rooms: [] },
        projection: {
          rooms: new Map(),
          activeCalls: [],
          users: {
            isDeleted: () => false,
            isDeactivated: (id: string) => id === deactivatedMentionUserId,
            view: () => null
          }
        },
        get mentionRoles() {
          return mentionRolesStore;
        }
      },
      connection: {
        get showConnectionLostBanner() {
          return connectionAttempts.get('failed')! >= 6;
        }
      }
    });
    vi.spyOn(serverRegistry, 'servers', 'get').mockReturnValue([
      {
        id: 'test-instance',
        url: 'https://rooms.example.test',
        name: 'Rooms',
        iconUrl: null,
        token: null,
        userId: null,
        userLogin: null,
        userDisplayName: null,
        userAvatarUrl: null,
        reauthRequiredAt: null,
        addedAt: 1
      }
    ]);
    vi.spyOn(serverRegistry, 'tryGetStore');
    // This component fixture supplies the store surface used by the catalogue and link pills.
    vi.mocked(serverRegistry.tryGetStore, { partial: true }).mockReturnValue(server.scope.store);
    userPreferences.composerEditor = 'visual';
    userPreferences.composerSendMode = 'modifier-enter';
    userPreferences.composerFormattingToolbarVisible = false;
    userPreferences.animations = 'automatic';
    window.getSelection()?.removeAllRanges();
    roomUnread.setRoomUnread.mockClear();
    roomStateMock.members = [];
    mentionSearchMock.mockReset().mockImplementation(async () => roomStateMock.members);
    roomStateMock.editState.eventId = null;
    roomStateMock.editState.originalBody = '';
    roomStateMock.editState.threadRootEventId = null;
    roomStateMock.editState.channelEchoEventId = null;
    roomStateMock.editState.canAddChannelEcho = false;
    roomStateMock.editState.canRemoveChannelEcho = false;
    roomStateMock.editState.startEdit.mockClear();
    roomStateMock.editState.cancelEdit.mockClear();
    roomStateMock.reactiveEditState = null;
    roomStateMock.replyState = new ReplyState();
    roomStateMock.quoteInsertionState = new QuoteInsertionState();
    roomStateMock.lastEditableMessage.getLastEditableMessage.mockReset();
    roomStateMock.lastEditableMessage.getLastEditableMessage.mockReturnValue(null);
    roomStateMock.lastEditableMessage.setFinder.mockClear();
    roomStateMock.scrollState.requestScrollToBottom.mockClear();
    toast.clear();
    Object.defineProperty(URL, 'createObjectURL', {
      value: vi.fn(() => 'blob:test'),
      configurable: true
    });
    Object.defineProperty(URL, 'revokeObjectURL', {
      value: vi.fn(),
      configurable: true
    });
    prepareFilesMock.mockReset();
    prepareFilesMock.mockImplementation(async (files: File[]) => files);
    mutationMock.mockReset();
    mutationMock.mockImplementation((_mutation, variables) => {
      if (variables?.input?.eventId)
        return Promise.resolve({ data: updateMutationData, error: null });
      return Promise.resolve({ data: mutationData, error: null });
    });
    createMessageConnectMock.mockReset();
    createMessageConnectMock.mockImplementation(async (input) => {
      const response = await mutationMock('connectCreateMessage', {
        input: { ...input, attachments: input.attachments ?? null }
      });
      if (response.error) throw response.error;
      return {
        event: response.data?.createMessage ?? null
      };
    });
    updateMessageConnectMock.mockReset();
    updateMessageConnectMock.mockResolvedValue(true);
    fetchLinkPreviewConnectMock.mockReset();
    fetchLinkPreviewConnectMock.mockResolvedValue(null);
    listRolesConnectMock.mockReset();
    listRolesConnectMock.mockResolvedValue({ roles: [] });
    mentionRolesStore = new MentionRolesStore({ listRoles: listRolesConnectMock });
    sessionStorage.clear();
    vi.clearAllMocks();
  });

  it.each(['visual', 'markdown'] as const)(
    'mounts a loaded %s editor without a pending frame',
    async (kind) => {
      userPreferences.composerEditor = kind;
      await loadEditor(kind);
      const { container } = await renderMessageComposer({ roomId: 'loaded-editor' });
      flushSync();
      expect(container.querySelector('[data-testid="message-input"]')).not.toBeNull();
    }
  );

  it('keeps the highlighted emoji when Delete changes only text after the cursor', async () => {
    userPreferences.composerEditor = 'markdown';
    const { container } = await renderMessageComposer({ roomId: 'emoji-highlight' });
    const editor = await findEditor(container);
    await userEvent.click(editor);
    await userEvent.keyboard(':he suffix');
    await userEvent.keyboard('{Home}{ArrowRight}{ArrowRight}{ArrowRight}{Delete}');
    expect(editor.textContent).toBe(':hesuffix');
    const selected = () => container.querySelector('.menu-item-active')?.textContent;
    await vi.waitFor(() => expect(selected()).toBeTruthy());
    const first = selected();
    await userEvent.keyboard('{ArrowDown}');
    const highlighted = selected();
    expect(highlighted).not.toBe(first);
    await userEvent.keyboard('{Delete}');
    expect(editor.textContent).toBe(':heuffix');
    expect(selected()).toBe(highlighted);
  });

  it.each([false, true])(
    'preserves emoji tone selection across Delete after the cursor with Escape=%s',
    async (escape) => {
      userPreferences.composerEditor = 'markdown';
      const { container } = await renderMessageComposer({ roomId: 'emoji-tone-highlight' });
      const editor = await findEditor(container);
      await userEvent.click(editor);
      await userEvent.keyboard(':thum suffix');
      await userEvent.keyboard(
        '{Home}{ArrowRight}{ArrowRight}{ArrowRight}{ArrowRight}{ArrowRight}{Delete}'
      );
      expect(editor.textContent).toBe(':thumsuffix');
      const selected = () => container.querySelector('.menu-item-active')?.textContent;
      await vi.waitFor(() => expect(selected()).toContain(':thumbsup:'));
      await userEvent.keyboard('{ArrowDown}{Enter}');
      expect(selected()).toContain('👎');
      await userEvent.keyboard(escape ? '{Escape}' : '{ArrowDown}');
      const highlighted = selected();
      expect(highlighted).toContain(escape ? ':thumbsdown:' : '👎🏻');
      await userEvent.keyboard('{Delete}');
      expect(editor.textContent).toBe(':thumuffix');
      expect(selected()).toBe(highlighted);
      expect(createMessageConnectMock).not.toHaveBeenCalled();
    }
  );

  describe.each(['visual', 'markdown'] as const)('%s emoji picker', (kind) => {
    it('inserts the registered custom spelling from picker and autocomplete', async () => {
      const { CustomEmoji } = await import('@chatto/api-types/api/v1/custom_emojis_pb');
      const row = new CustomEmoji({
        id: 'kitty',
        display: { name: 'PartyKitty', imageUrl: '/assets/emoji/id/first' }
      });
      const byName = new SvelteMap<string, InstanceType<typeof CustomEmoji>>();
      Object.assign(server.scope.store, {
        customEmojis: { byName, byId: new Map([[row.id, row]]) }
      });
      userPreferences.composerEditor = kind;
      const { container } = await renderMessageComposer({ roomId: 'custom-emoji' });
      const editor = await findEditor(container);
      await userEvent.click(editor);
      await userEvent.keyboard(':partykitt');
      byName.set('partykitty', row);
      await expect.element(page.getByText(':PartyKitty:', { exact: true }).first()).toBeVisible();
      await userEvent.keyboard('{Tab}');
      await expect.element(editor).toMatchTextContent(':PartyKitty:');
      await userEvent.keyboard('hello!{ArrowLeft}{Shift>}{ArrowRight}{/Shift}');
      await page.getByRole('button', { name: 'Insert emoji', exact: true }).click();
      await page.getByRole('textbox', { name: 'Search emojis...' }).fill('PARTYKITTY');
      await page.getByTitle('PartyKitty', { exact: true }).click();
      await settleEditorFocus();
      await userEvent.keyboard('world');
      await expect.element(editor).toMatchTextContent(':PartyKitty: hello :PartyKitty: world');
      expect(createMessageConnectMock).not.toHaveBeenCalled();
    });

    it.each([false, true])(
      'inserts at the selection and restores focus with touch=%s',
      async (touch) => {
        if (touch) mockTouchPrimaryPointer();
        userPreferences.composerEditor = kind;
        const { container } = await renderMessageComposer({ roomId: 'emoji-room' });
        const editor = await findEditor(container);
        await userEvent.click(editor);
        await userEvent.keyboard('Hello world');
        await userEvent.keyboard('{ArrowLeft}{ArrowLeft}{ArrowLeft}{ArrowLeft}{ArrowLeft}');
        await page.getByRole('button', { name: 'Insert emoji', exact: true }).click();
        const search = page.getByRole('textbox', { name: 'Search emojis...' });
        if (!touch) {
          await search.fill('wave');
          await page.getByTitle('wave', { exact: true }).click();
          await userEvent.keyboard('{Escape}');
          await expect.element(search).toHaveValue('wave');
          await userEvent.keyboard('{Escape}');
          await expect.element(search).toHaveValue('');
        }
        await search.fill('grinning');
        await page.getByTitle('grinning', { exact: true }).click();
        await expect.element(page.getByRole('dialog')).not.toBeInTheDocument();
        await settleEditorFocus();
        await expect.element(editor).toHaveFocus();
        await userEvent.keyboard('!');
        await expect.element(editor).toMatchTextContent('Hello 😀!world');
        expect(createMessageConnectMock).not.toHaveBeenCalled();

        await userEvent.keyboard('{Shift>}{ArrowLeft}{ArrowLeft}{/Shift}');
        await page.getByRole('button', { name: 'Insert emoji', exact: true }).click();
        await page.getByRole('textbox', { name: 'Search emojis...' }).fill('rocket');
        await page.getByTitle('rocket', { exact: true }).click();
        await expect.element(editor).toMatchTextContent('Hello 🚀world');
      }
    );

    it('dismisses without changing the draft and disables the picker when posting is denied', async () => {
      userPreferences.composerEditor = kind;
      const rendered = await renderMessageComposer({ roomId: 'emoji-room' });
      const editor = await findEditor(rendered.container);
      await userEvent.click(editor);
      await userEvent.keyboard('Keep me');
      const button = page.getByRole('button', { name: 'Insert emoji', exact: true });
      await button.click();
      await userEvent.keyboard('{Escape}');
      await expect.element(button).toHaveFocus();
      await expect.element(editor).toMatchTextContent('Keep me');
      await button.click();
      await rendered.rerender({ roomId: 'emoji-room', canPost: false });
      await expect.element(button).toBeDisabled();
      await expect.element(page.getByRole('dialog')).not.toBeInTheDocument();
      await rendered.rerender({ roomId: 'emoji-room', canPost: true });
      await expect.element(button).toBeEnabled();
      await expect.element(page.getByRole('dialog')).not.toBeInTheDocument();
    });
  });

  describe('explicit Reply focus on touch devices', () => {
    async function renderReplyHarness(props: ComponentProps<typeof ReplyFocusTestHarness>) {
      const rendered = await render(ReplyFocusTestHarness, { props });
      // Exercise the real asynchronous sheet teardown without paying the full
      // 240 ms animation cost on each open and close.
      rendered.container.style.setProperty('--motion-duration-pane', '60ms');
      return rendered;
    }

    it.each(['visual', 'markdown'] as const)(
      'focuses the %s editor after sheet teardown, including repeated replies and thread replies',
      async (kind) => {
        mockTouchPrimaryPointer();
        userPreferences.composerEditor = kind;
        for (const threadRootEventId of [null, 'thread-root']) {
          const rendered = await renderReplyHarness({
            event: postedMessageEvent('reply-target'),
            threadRootEventId
          });
          const editor = await findEditor(
            rendered.container,
            threadRootEventId ? 'thread-reply-input' : 'message-input'
          );
          await settleEditorFocus();
          await expect.element(editor).not.toHaveFocus();
          await userEvent.click(editor);
          await userEvent.keyboard('Keep this draft');
          await userEvent.keyboard('{ArrowLeft}');
          const opener = page.getByRole('button', { name: 'Open message actions' });
          for (let attempt = 0; attempt < 2; attempt++) {
            await opener.click();
            await page.getByRole('button', { name: 'Reply', exact: true }).click();
            await expect.element(page.getByRole('dialog')).not.toBeInTheDocument();
            await settleEditorFocus();
            await expect.element(editor).toHaveFocus();
            await userEvent.keyboard('X');
            await expect
              .element(editor)
              .toMatchTextContent(`Keep this draf${'X'.repeat(attempt + 1)}t`);
            expect(roomStateMock.replyState!.messageEventId).toBe('reply-target');
          }
          await opener.click();
          await page.getByRole('button', { name: 'Close', exact: true }).click();
          await expect.element(page.getByRole('dialog')).not.toBeInTheDocument();
          await settleEditorFocus();
          await expect.element(editor).not.toHaveFocus();
          await rendered.unmount();
        }
      }
    );

    it.each(['visual', 'markdown'] as const)(
      'keeps a selected quote in the %s editor',
      async (kind) => {
        mockTouchPrimaryPointer();
        userPreferences.composerEditor = kind;
        const rendered = await renderReplyHarness({
          event: postedMessageEvent('quoted-target'),
          quote: 'Selected quote'
        });
        const editor = await findEditor(rendered.container);
        await page.getByRole('button', { name: 'Open message actions' }).click();
        await page.getByRole('button', { name: 'Reply', exact: true }).click();
        await settleEditorFocus();
        await expect.element(editor).toHaveFocus();
        await expect.element(editor).toMatchTextContent(/Selected quote/);
      }
    );

    it('does not focus a disabled or unmounted composer', async () => {
      mockTouchPrimaryPointer();
      const rendered = await renderMessageComposer({
        roomId: 'discard-reply-focus',
        canPost: false
      });
      const editor = await findEditor(rendered.container);
      const reply = roomStateMock.replyState!;
      reply.startReply('target', 'Author', 'excerpt');
      roomStateMock.focus?.();
      await settleEditorFocus();
      await rendered.rerender({ canPost: true });
      await settleEditorFocus();
      await expect.element(editor).not.toHaveFocus();
      roomStateMock.focus?.();
      await rendered.unmount();
      expect(roomStateMock.focus).toBeUndefined();
      const next = await renderMessageComposer({ roomId: 'next-pane' });
      const nextEditor = await findEditor(next.container);
      await settleEditorFocus();
      await expect.element(nextEditor).not.toHaveFocus();
    });
  });

  afterEach(async () => {
    if (window.innerWidth !== 1280) await page.viewport(1280, 900);
    if (matchMedia('(any-pointer: coarse)').matches) {
      await cdp().send('Emulation.setTouchEmulationEnabled', { enabled: false });
    }
    vi.useRealTimers();
    window.getSelection()?.removeAllRanges();
    vi.restoreAllMocks();
  });

  describe('form rendering', () => {
    it.each([
      ['markdown', '@he', '@here', 'Tab'],
      ['visual', '@al', '@all', 'Enter']
    ] as const)(
      'completes a room-wide mention in the %s editor',
      async (kind, partial, handle, key) => {
        userPreferences.composerEditor = kind;
        roomStateMock.members = Array.from({ length: 20 }, (_, i) =>
          roomMember(`member_${handle.slice(1)}_${i}`)
        );
        const { container } = await renderMessageComposer({ roomId: 'room-wide-mention' });
        const editor = await findEditor(container);
        await typeEditorKeys(editor, partial);
        await vi.waitFor(() =>
          expect(
            container.querySelector('[data-testid="mention-autocomplete"] .menu-item-active')
              ?.textContent
          ).toContain(handle)
        );
        await userEvent.keyboard(`{${key}}`);
        await vi.waitFor(() => expect(editor.textContent).toBe(handle + ' '));
        expect(mutationMock).not.toHaveBeenCalled();
      }
    );

    it.each([
      ['markdown', '#', 'room'],
      ['visual', '#', 'room'],
      ['markdown', '@', 'mention'],
      ['visual', '@', 'mention'],
      ['markdown', '@ali', 'mention'],
      ['visual', '@ali', 'mention']
    ] as const)('keeps %s text %s when Space is typed', async (kind, trigger, picker) => {
      userPreferences.composerEditor = kind;
      roomStateMock.members = [roomMember('alice')];
      server.scope.store.roomList.rooms.push({
        id: 'R123456789abcde',
        name: 'Design Team',
        type: RoomKind.CHANNEL,
        isUniversal: false,
        viewerIsMember: false,
        viewerCanJoinRoom: true,
        viewerCanManageRoom: false,
        members: []
      });
      const { container } = await renderMessageComposer({ roomId: 'bare-trigger' });
      const editor = await findEditor(container);
      await typeEditorKeys(editor, `See ${trigger}`);
      // Bare @ opens suggestions only when the composer enables openOnAt.
      if (trigger !== '@') {
        await vi.waitFor(() =>
          expect(container.querySelector(`[data-testid="${picker}-autocomplete"]`)).toBeTruthy()
        );
      }
      await userEvent.keyboard(' ');
      await tick();
      expect(container.querySelector(`[data-testid="${picker}-autocomplete"]`)).toBeNull();
      expect(editor.textContent).toBe(`See ${trigger} `);
      expect(mutationMock).not.toHaveBeenCalled();
    });

    it.each([
      ['markdown', ' '],
      ['markdown', 'Enter'],
      ['markdown', 'Tab'],
      ['visual', ' '],
      ['visual', 'Enter'],
      ['visual', 'Tab']
    ] as const)('handles room completion in %s with %s without sending', async (kind, key) => {
      userPreferences.composerEditor = kind;
      const targetRoomId = 'R123456789abcde';
      const url = `https://rooms.example.test/chat/-/${targetRoomId}`;
      vi.spyOn(serverRegistry, 'getServer').mockReturnValue({
        id: 'test-instance',
        url: 'https://rooms.example.test',
        name: 'Rooms',
        iconUrl: null,
        token: null,
        userId: null,
        userLogin: null,
        userDisplayName: null,
        userAvatarUrl: null,
        reauthRequiredAt: null,
        addedAt: 1
      });
      server.scope.store.roomList.rooms.push({
        id: targetRoomId,
        name: 'Design Team',
        type: RoomKind.CHANNEL,
        isUniversal: false,
        viewerIsMember: false,
        viewerCanJoinRoom: true,
        viewerCanManageRoom: false,
        members: []
      });
      const { container } = await renderMessageComposer({ roomId: 'room-completion' });
      const editor = await findEditor(container);
      await typeEditorKeys(editor, '#designteam');
      await vi.waitFor(() =>
        expect(container.querySelector('[data-testid="room-autocomplete"]')).toBeTruthy()
      );
      if (key === ' ') {
        await userEvent.keyboard(' ');
        await tick();
      } else {
        await pressEditorKey(editor, key);
      }
      expect(mutationMock).not.toHaveBeenCalled();
      expect(container.querySelector('[data-testid="room-autocomplete"]')).toBeNull();
      // Ignore visual-editor decorations; assert the actual editable text.
      const content = editor.cloneNode(true) as HTMLElement;
      content.querySelectorAll('.ProseMirror-widget').forEach((node) => node.remove());
      const text =
        kind === 'markdown'
          ? EditorView.findFromDOM(editor)?.state.doc.toString()
          : content.textContent;
      expect(text).toBe(key === ' ' ? '#designteam ' : url + ' ');
    });

    it.each([
      ['markdown', '#dgtm'],
      ['visual', '#dgtm'],
      ['markdown', '@lc'],
      ['visual', '@lc'],
      ['markdown', ':fre'],
      ['visual', ':fre']
    ] as const)(
      'navigates fuzzy matches with arrows and confirms with Tab in %s for %s',
      async (kind, query) => {
        userPreferences.composerEditor = kind;
        roomStateMock.members = [roomMember('alice'), roomMember('alicia')];
        for (const [id, name] of [
          ['R123456789abcde', 'Design Team'],
          ['R123456789abcdf', 'Design Team Two']
        ]) {
          server.scope.store.roomList.rooms.push({
            id,
            name,
            type: RoomKind.CHANNEL,
            isUniversal: false,
            viewerIsMember: false,
            viewerCanJoinRoom: true,
            viewerCanManageRoom: false,
            members: []
          });
        }
        const { container } = await renderMessageComposer({ roomId: 'fuzzy-tab-selection' });
        const editor = await findEditor(container);
        await typeEditorKeys(editor, query);
        await vi.waitFor(() =>
          expect(container.querySelectorAll('.menu-item').length).toBeGreaterThan(1)
        );
        const labels = [...container.querySelectorAll('.menu-item')].map(
          (item) => item.textContent
        );
        for (let index = 1; index <= labels.length; index++) {
          await pressEditorKey(editor, 'ArrowDown');
          expect(container.querySelector('.menu-item-active')?.textContent).toBe(
            labels[index % labels.length]
          );
          expect(editor.textContent).toBe(query);
          expect(document.activeElement).toBe(editor);
        }
        await pressEditorKey(editor, 'Tab');
        expect(container.querySelector('.menu-item-active')).toBeNull();
        expect(editor.textContent).not.toBe(query);
        expect(document.activeElement).toBe(editor);
        expect(mutationMock).not.toHaveBeenCalled();
      }
    );

    it.each([
      ['markdown', '@alice', 'Tab', '@alice '],
      ['visual', '@alice', 'Tab', '@alice '],
      ['markdown', ':headshakingvertically', 'Tab', '🙂‍↕️ '],
      ['visual', ':headshakingvertically', 'Tab', '🙂‍↕️ '],
      ['markdown', '@alice', 'Enter', '@alice '],
      ['visual', '@alice', 'Enter', '@alice '],
      ['markdown', ':headshakingvertically', 'Enter', '🙂‍↕️ '],
      ['visual', ':headshakingvertically', 'Enter', '🙂‍↕️ ']
    ] as const)(
      'inserts the sole %s match for %s with %s and a removable trailing space',
      async (kind, query, key, expected) => {
        userPreferences.composerEditor = kind;
        roomStateMock.members = [roomMember('alice'), roomMember('alicia')];
        const { container } = await renderMessageComposer({ roomId: 'sole-tab-match' });
        const editor = await findEditor(container);
        await typeEditorKeys(editor, query);
        await vi.waitFor(() => expect(container.querySelectorAll('.menu-item')).toHaveLength(1));
        await pressEditorKey(editor, key);
        expect(editor.textContent).toBe(expected);
        expect(document.activeElement).toBe(editor);
        expect(container.querySelector('.menu-item')).toBeNull();
        expect(mutationMock).not.toHaveBeenCalled();
        await userEvent.keyboard('{Backspace}');
        expect(editor.textContent).toBe(expected.slice(0, -1));
      }
    );

    it('renders the TipTap editor', async () => {
      const { container } = await renderMessageComposer({ roomId: 'room_456' });

      await expect.element(await findEditor(container)).toBeInTheDocument();
    });

    it('renders the attachment button', async () => {
      const { container } = await renderMessageComposer({ roomId: 'room_456' });

      await expect.element(q(container, 'button[title="Attach file"]')).toBeInTheDocument();
    });

    it('renders the timestamp insertion button', async () => {
      const { container } = await renderMessageComposer({ roomId: 'room_456' });

      await findEditor(container);
      await expect
        .element(q(container, 'button[aria-label="Insert timestamp"]'))
        .toBeInTheDocument();
    });

    it('keeps the editor and message actions in one compact input row', async () => {
      const { container } = await renderMessageComposer({ roomId: 'room_456' });

      const editor = await findEditor(container);
      const surface = q(container, '[data-testid="composer-input-surface"]');
      const editorRow = q(container, '[data-testid="composer-editor-row"]');
      const actions = q(container, '[data-testid="composer-action-toolbar"]');

      expect(editorRow?.contains(editor)).toBe(true);
      expect(surface?.contains(editorRow)).toBe(true);
      expect(actions?.contains(q(container, 'button[title="Attach file"]'))).toBe(true);
      expect(actions?.contains(q(container, 'button[aria-label="Insert timestamp"]'))).toBe(true);
      expect(actions?.contains(q(container, 'button[aria-label="Send: Send message"]'))).toBe(true);
      expect(surface).toHaveClass('chat-input-surface');
      expect(q(container, '[data-testid="composer-formatting-shelf"]')).toBeNull();
    });

    it('toggles, persists, and restores the formatting shelf without losing editor focus', async () => {
      const first = await renderMessageComposer({ roomId: 'formatting-shelf-first' });
      const editor = await findEditor(first.container);
      await userEvent.click(editor);
      const toggle = q(
        first.container,
        'button[aria-label="Formatting options"]'
      ) as HTMLButtonElement;

      await userEvent.click(toggle);

      await expect.element(toggle).toHaveAttribute('aria-expanded', 'true');
      await expect.element(toggle).toHaveAttribute('aria-pressed', 'true');
      expect(toggle.getAttribute('aria-controls')).toBe(
        q(first.container, '[data-testid="composer-formatting-shelf"]')?.id
      );
      expect(document.activeElement).toBe(editor);
      expect(userPreferences.composerFormattingToolbarVisible).toBe(true);
      expect(
        q(first.container, '[data-testid="composer-formatting-shelf"] [role="group"]')
      ).toHaveClass('pill-button-group-compact');

      await first.unmount();
      const second = await renderMessageComposer({ roomId: 'formatting-shelf-second' });
      await findEditor(second.container);
      expect(q(second.container, '[data-testid="composer-formatting-shelf"]')).toBeTruthy();
    });

    it.each([
      ['visual', false],
      ['visual', true],
      ['markdown', false],
      ['markdown', true]
    ] as const)(
      'preserves %s selection during reconnect while editing=%s',
      async (kind, editing) => {
        userPreferences.composerEditor = kind;
        const body = 'First paragraph\n\nSecond paragraph with enough text to edit';
        if (editing) {
          roomStateMock.editState.eventId = 'cursor-edit';
          roomStateMock.editState.originalBody = body;
        } else {
          sessionStorage.setItem('chatto:draft:cursor-reconnect', body);
        }
        const { container } = await renderMessageComposer(
          { roomId: 'cursor-reconnect' },
          { exactRoomId: true }
        );
        const editor = await findEditor(container);
        await expect.element(editor).toMatchTextContent('Second paragraph');
        await userEvent.click(editor);
        await selectEditorContents(editor);
        await userEvent.keyboard('{ArrowLeft}{ArrowRight}{ArrowRight}{ArrowRight}');
        const selection = window.getSelection()!;
        const anchor = selection.anchorNode;
        const offset = selection.anchorOffset;
        const originalText = editor.textContent;

        connectionAttempts.set('failed', 1);
        await settleEditorFocus();

        expect(editor.textContent).toBe(originalText);
        expect(selection.anchorNode).toBe(anchor);
        expect(selection.anchorOffset).toBe(offset);
        await userEvent.keyboard('X');
        expect(editor.textContent).toContain('FirXst paragraph');
      }
    );

    it.each(['visual', 'markdown'] as const)(
      'does not steal %s focus on connection recovery or permission changes',
      async (kind) => {
        userPreferences.composerEditor = kind;
        const rendered = await renderMessageComposer({ roomId: 'focus-recovery' });
        const editor = await findEditor(rendered.container);
        await expect.element(editor).toHaveFocus();
        await userEvent.keyboard('Keep this selection');
        await selectEditorContents(editor);
        const outside = document.createElement('button');
        outside.textContent = 'Outside';
        rendered.container.append(outside);
        await userEvent.click(outside);
        connectionAttempts.set('failed', 6);
        await tick();
        connectionAttempts.set('failed', 0);
        await rendered.rerender({ canPost: false });
        await rendered.rerender({ canPost: true });
        await settleEditorFocus();
        await expect.element(outside).toHaveFocus();
        await expect.element(editor).toMatchTextContent('Keep this selection');
      }
    );

    it('defers initial autofocus until editable and cancels it when autofocus is disabled', async () => {
      const rendered = await renderMessageComposer({ roomId: 'deferred-focus', canPost: false });
      const editor = await findEditor(rendered.container);
      await expect.element(editor).not.toHaveFocus();
      await rendered.rerender({ canPost: true });
      await expect.element(editor).toHaveFocus();
      const outside = document.createElement('button');
      outside.textContent = 'Outside';
      rendered.container.append(outside);
      await userEvent.click(outside);
      await rendered.rerender({ roomId: 'next-focus', canPost: false });
      await rendered.rerender({ autoFocus: false, canPost: true });
      await expect.element(outside).toHaveFocus();
      await rendered.rerender({ autoFocus: true });
      await expect.element(editor).toHaveFocus();
      await userEvent.click(outside);
      roomStateMock.replyState!.startReply('reply-target', 'Reply target', 'excerpt');
      await expect.element(editor).toHaveFocus();
      await userEvent.click(outside);
      await rendered.rerender({ roomId: 'another-room' });
      await expect.element(editor).toHaveFocus();
    });

    it.each(['visual', 'markdown'] as const)(
      'restores the %s caret when clicking composer padding after blur',
      async (kind) => {
        userPreferences.composerEditor = kind;
        const { container } = await renderMessageComposer({ roomId: `refocus-${kind}` });
        const editor = await findEditor(container);
        const surface = q(container, '[data-testid="composer-input-surface"]')!;
        // Component tests omit app CSS; provide a real padding hit area.
        surface.style.padding = '20px';
        const outside = document.createElement('button');
        outside.textContent = 'Outside composer';
        container.append(outside);

        await userEvent.click(editor);
        await userEvent.keyboard('First paragraph');
        await selectEditorContents(editor);
        await userEvent.keyboard('{ArrowLeft}{ArrowRight}{ArrowRight}{ArrowRight}');
        await userEvent.click(outside);
        await userEvent.click(surface, { position: { x: 4, y: 4 } });

        await expect.element(editor).toHaveFocus();
        await expect
          .poll(() => editor.contains(window.getSelection()?.anchorNode ?? null))
          .toBe(true);
        await userEvent.keyboard('X');
        expect(editor.textContent).toBe('FirXst paragraph');
      }
    );

    it('preserves an editor selection when a mouse drag ends over composer padding', async () => {
      const { container } = await renderMessageComposer({ roomId: 'room-selection-padding' });
      const editor = await findEditor(container);
      const surface = q(container, '[data-testid="composer-input-surface"]')!;
      await typeInEditor(editor, 'keep this selected');
      // TipTap applies focus on the next animation frame. Let it finish, so
      // that a late focus command cannot collapse the selection below.
      await settleEditorFocus();
      await selectEditorContents(editor);
      expect(window.getSelection()?.toString()).toBe('keep this selected');

      editor.dispatchEvent(
        new PointerEvent('pointerdown', { bubbles: true, button: 0, pointerType: 'mouse' })
      );
      surface.dispatchEvent(
        new PointerEvent('pointerup', { bubbles: true, button: 0, pointerType: 'mouse' })
      );
      surface.dispatchEvent(new MouseEvent('click', { bubbles: true, button: 0 }));
      await tick();

      expect(window.getSelection()?.toString()).toBe('keep this selected');
    });

    it.each(
      (
        [
          ['visual', false],
          ['visual', true],
          ['markdown', false],
          ['markdown', true]
        ] as const
      ).flatMap(([mode, touch]) =>
        [767, 768, 1280].map((viewport) => [mode, touch, viewport] as const)
      )
    )(
      'keeps the %s editor usable across composer widths with touch=%s at viewport=%s',
      async (mode, touch, viewport) => {
        await page.viewport(viewport, 900);
        await cdp().send('Emulation.setTouchEmulationEnabled', { enabled: touch });
        expect(matchMedia('(any-pointer: coarse)').matches).toBe(touch);
        userPreferences.composerEditor = mode;
        const largeTargets = touch;
        const { container } = await renderMessageComposer({
          roomId: 'narrow-composer',
          showCreateThread: true,
          showAlsoSendToChannel: true
        });
        const editor = await findEditor(container);
        const row = q(container, '[data-testid="composer-editor-row"]')!;
        const actions = q(container, '[data-testid="composer-action-toolbar"]')!;
        const surface = q(container, '[data-testid="composer-input-surface"]')!;
        for (const draft of ['', 'A readable message\nWith another line']) {
          if (draft) {
            await typeInEditor(editor, 'A readable message');
            await userEvent.keyboard('{Shift>}{Enter}{/Shift}With another line');
          }
          editor.focus();
          const selection = window.getSelection();
          const anchorNode = selection?.anchorNode;
          const anchorOffset = selection?.anchorOffset;
          // Check the mounted editor at every width. Initial autofocus has
          // already finished, so there is no need to wait for it again.
          function expectEditorPreserved() {
            expect(q(container, '[data-testid="message-input"]')).toBe(editor);
            expect(editor.contains(document.activeElement)).toBe(true);
            expect(selection?.anchorNode).toBe(anchorNode);
            expect(selection?.anchorOffset).toBe(anchorOffset);
            if (draft) expect(editor.textContent).toContain('A readable message');
          }
          for (const width of [200, 320, 390, 399, 400, 480, 520, 559, 560, 800, 320]) {
            // The outer composer adds 8 px padding on each side of its query box.
            container.style.width = `${width + 16}px`;
            expect(getComputedStyle(document.body).fontSize).toBe('16px');
            const stacked = width < 400 || draft !== '';
            await expect
              .poll(() => getComputedStyle(row.parentElement!).display)
              .toBe(stacked ? 'grid' : 'flex');
            const formattingToggle = surface.querySelector('button[aria-controls]')!;
            if (stacked) {
              expect(actions.getBoundingClientRect().top).toBeGreaterThanOrEqual(
                row.getBoundingClientRect().bottom
              );
              expect(formattingToggle.getBoundingClientRect().top).toBeGreaterThanOrEqual(
                row.getBoundingClientRect().bottom
              );
              expect(row.getBoundingClientRect().width).toBeGreaterThan(width - 30);
            } else {
              expect(actions.getBoundingClientRect().top).toBeLessThan(
                row.getBoundingClientRect().bottom
              );
              expect(formattingToggle.getBoundingClientRect().top).toBeLessThan(
                row.getBoundingClientRect().bottom
              );
              if (largeTargets) {
                const editorCenter =
                  row.getBoundingClientRect().top + row.getBoundingClientRect().height / 2;
                for (const button of surface.querySelectorAll('button')) {
                  const box = button.getBoundingClientRect();
                  expect(Math.abs(box.top + box.height / 2 - editorCenter)).toBeLessThanOrEqual(1);
                }
              }
            }
            const attachment = q(actions, 'button[title="Attach file"]')!.getBoundingClientRect();
            const timestamp = q(
              actions,
              'button[aria-label="Insert timestamp"]'
            )!.getBoundingClientRect();
            const send = q(
              actions,
              'button[aria-label="Send: Send message"]'
            )!.getBoundingClientRect();
            const trailingGroup = q(
              actions,
              'button[aria-label="Send: Send message"]'
            )!.parentElement!.parentElement!.getBoundingClientRect();
            expect(timestamp.left).toBeGreaterThanOrEqual(attachment.right);
            expect(send.right).toBeCloseTo(actions.getBoundingClientRect().right, 0);
            if (timestamp.top === send.top) {
              expect(trailingGroup.left - timestamp.right).toBeCloseTo(4, 0);
            } else {
              // When the groups wrap, each row still ends at the right edge.
              expect(timestamp.right).toBeCloseTo(actions.getBoundingClientRect().right, 0);
            }
            for (const button of surface.querySelectorAll('button')) {
              expect(button.getBoundingClientRect().height).toBe(largeTargets ? 44 : 28);
              expect(button.getBoundingClientRect().width).toBeGreaterThanOrEqual(
                largeTargets ? 44 : 28
              );
              expect(button.getBoundingClientRect().right).toBeLessThanOrEqual(
                surface.getBoundingClientRect().right
              );
              const icon = button.querySelector('.iconify');
              if (icon) expect(icon.getBoundingClientRect().width).toBe(largeTargets ? 20 : 15);
            }
            expect(surface.scrollWidth).toBeLessThanOrEqual(surface.clientWidth);
            expectEditorPreserved();
          }
          // At a wide width the container query no longer forces a stacked
          // layout. Check the result after the height observer and its frame.
          container.style.width = '816px';
          await settleEditorFocus();
          // The height observer queues its own frame after the helper's last one.
          await new Promise(requestAnimationFrame);
          await tick();
          expect(getComputedStyle(row.parentElement!).display).toBe(draft ? 'grid' : 'flex');
          expectEditorPreserved();
        }
      }
    );

    it.each(['visual', 'markdown'] as const)(
      'keeps a wrapped %s draft expanded until cleared or sent',
      async (mode) => {
        userPreferences.composerEditor = mode;
        const { container } = await renderMessageComposer({
          roomId: 'height-layout',
          showCreateThread: true
        });
        container.style.width = '616px';
        const editor = await findEditor(container);
        const row = q(container, '[data-testid="composer-editor-row"]')!;
        const inputRow = row.parentElement!;
        await expect.poll(() => getComputedStyle(inputRow).display).toBe('flex');

        // This text wraps beside the actions, but fits one line with the full width.
        await typeInEditor(editor, 'W'.repeat(32));
        await expect.poll(() => getComputedStyle(inputRow).display).toBe('grid');
        await expect.poll(() => row.getBoundingClientRect().height).toBeLessThan(50);
        const selection = window.getSelection();
        const anchor = selection?.anchorNode;
        const offset = selection?.anchorOffset;
        for (let frame = 0; frame < 3; frame++) {
          await new Promise(requestAnimationFrame);
          expect(getComputedStyle(inputRow).display).toBe('grid');
        }
        expect(await findEditor(container)).toBe(editor);
        expect(selection?.anchorNode).toBe(anchor);
        expect(selection?.anchorOffset).toBe(offset);

        await typeInEditor(editor, '');
        await expect.poll(() => getComputedStyle(inputRow).display).toBe('flex');
        await typeInEditor(editor, 'Short draft');
        expect(getComputedStyle(inputRow).display).toBe('flex');
        await typeInEditor(editor, 'W'.repeat(32));
        await expect.poll(() => getComputedStyle(inputRow).display).toBe('grid');
        await userEvent.click(q(container, 'button[aria-label="Send: Send message"]')!);
        await expect.poll(() => getComputedStyle(inputRow).display).toBe('flex');
        expect(editor.textContent).not.toContain('W'.repeat(32));
      }
    );

    it.each(['visual', 'markdown'] as const)(
      'retains the mounted %s draft and focus through viewport and capability changes',
      async (mode) => {
        userPreferences.composerEditor = mode;
        const { container } = await renderMessageComposer({ roomId: 'responsive-draft' });
        const editor = await findEditor(container);
        await typeInEditor(editor, 'Keep this draft');
        editor.focus();
        for (const touch of [true, false, true]) {
          await cdp().send('Emulation.setTouchEmulationEnabled', { enabled: touch });
          for (const width of [767, 768, 1280, 390]) {
            await page.viewport(width, 900);
            const button = q(container, 'button[aria-label="Send: Send message"]')!;
            await expect.poll(() => button.getBoundingClientRect().height).toBe(touch ? 44 : 28);
            expect(await findEditor(container)).toBe(editor);
            expect(editor.textContent).toContain('Keep this draft');
            expect(
              editor.contains(document.activeElement) || editor === document.activeElement
            ).toBe(true);
          }
        }
      }
    );

    it.each(
      [false, true].flatMap((touch) =>
        [767, 768, 1280].map((viewport) => [touch, viewport] as const)
      )
    )(
      'keeps formatting controls on one row with touch=%s at viewport=%s',
      async (touch, viewport) => {
        await page.viewport(viewport, 900);
        const largeTargets = touch;
        await cdp().send('Emulation.setTouchEmulationEnabled', { enabled: touch });
        expect(matchMedia('(any-pointer: coarse)').matches).toBe(touch);
        const { container } = await renderMessageComposer({ roomId: 'room_456' });

        await findEditor(container);
        await openFormattingShelf(container);

        container.style.width = '336px';
        expect(q(container, '[data-testid="message-composer"]')).toHaveClass('@container/composer');
        const toolbar = q(container, '[data-testid="composer-formatting-toolbar"]')!;
        expect(toolbar).toHaveClass('overflow-x-auto');
        for (const button of toolbar.querySelectorAll('button')) {
          await expect
            .poll(() => button.getBoundingClientRect().height)
            .toBe(largeTargets ? 44 : 28);
          expect(button.getBoundingClientRect().width).toBeGreaterThanOrEqual(
            largeTargets ? 44 : 28
          );
          expect(button.querySelector('.iconify')!.getBoundingClientRect().width).toBe(
            largeTargets ? 20 : 15
          );
        }
        expect(toolbar.scrollWidth).toBeGreaterThan(toolbar.clientWidth);
        toolbar.scrollLeft = toolbar.scrollWidth;
        await expect.poll(() => toolbar.scrollLeft).toBeGreaterThan(0);
        const buttons = toolbar.querySelectorAll('button');
        const lastButton = buttons[buttons.length - 1];
        expect(lastButton.getBoundingClientRect().right).toBeLessThanOrEqual(
          toolbar.getBoundingClientRect().right + 1
        );
        expect(lastButton.getBoundingClientRect().top).toBe(buttons[0].getBoundingClientRect().top);
      }
    );

    it('hides attachment controls when uploads are not allowed', async () => {
      const { container } = await renderMessageComposer({ roomId: 'room_456', canAttach: false });

      await findEditor(container);
      expect(q(container, 'button[title="Attach file"]')).toBeNull();
      expect(q(container, 'input[type="file"]')).toBeNull();
    });

    it('renders hidden file input', async () => {
      const { container } = await renderMessageComposer({ roomId: 'room_456' });

      const fileInput = q(container, 'input[type="file"]');
      await expect.element(fileInput).toBeInTheDocument();
      await expect.element(fileInput).toHaveClass('hidden');
    });

    it('editor has correct placeholder', async () => {
      const { container } = await renderMessageComposer({ roomId: 'room_456' });

      await findEditor(container);
      // TipTap Placeholder extension sets data-placeholder on the empty paragraph
      await expect
        .element(q(container, 'p.is-editor-empty[data-placeholder="Type a message..."]'))
        .toBeInTheDocument();
    });
  });

  describe('Markdown editor integration', () => {
    beforeEach(() => {
      userPreferences.composerEditor = 'markdown';
    });

    it('mounts CodeMirror without mounting TipTap and restores source drafts', async () => {
      sessionStorage.setItem('chatto:draft:markdown-draft', '**saved** draft');
      const { container } = await renderMessageComposer(
        { roomId: 'markdown-draft' },
        { exactRoomId: true }
      );
      const editor = await findEditor(container);

      expect(q(container, '[data-composer-editor="markdown"]')).toBeTruthy();
      expect(q(container, '[data-composer-editor="visual"]')).toBeNull();
      await expect.element(editor).toMatchTextContent('**saved** draft');
    });

    it('keeps input and HTTP submission available when realtime is disconnected', async () => {
      connectionAttempts.set('failed', 6);
      const { container, roomId } = await renderMessageComposer({ roomId: 'disconnected-send' });
      const editor = await findEditor(container);
      await typeEditorKeys(editor, 'Send over HTTP');
      await pressEditorKey(editor, 'Enter', { ctrlKey: true });
      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({ roomId, body: 'Send over HTTP' });
    });

    it('formats and submits Markdown source with Ctrl+Enter', async () => {
      const { container, roomId } = await renderMessageComposer({ roomId: 'markdown-send' });
      const editor = await findEditor(container);
      await openFormattingShelf(container);
      await typeEditorKeys(editor, 'first');
      await userEvent.click(q(container, 'button[aria-label="Bullet list"]')!);

      await expect.element(editor).toMatchTextContent('- first');
      await expect
        .element(q(container, 'button[aria-label="Bullet list"]'))
        .toHaveAttribute('aria-pressed', 'true');
      await pressEditorKey(editor, 'Enter', { ctrlKey: true });

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({ roomId, body: '- first' });
    });

    it('uses CodeMirror line indentation with the toolbar', async () => {
      const { container } = await renderMessageComposer({ roomId: 'markdown-list-indent' });
      const editor = await findEditor(container);
      await openFormattingShelf(container);
      const indent = q(container, 'button[aria-label="Indent"]') as HTMLButtonElement;
      const outdent = q(container, 'button[aria-label="Outdent"]') as HTMLButtonElement;

      await vi.waitFor(() => expect(indent.disabled).toBe(false));
      expect(outdent.disabled).toBe(false);
      await typeEditorKeys(editor, 'first');
      await pressEditorKey(editor, 'Enter');
      await userEvent.type(editor, 'second');

      // One real click covers the pointer path. Each real click waits for several
      // frames, which are slow when the full suite runs in parallel.
      await userEvent.click(indent);
      await vi.waitFor(() =>
        expect([...editor.querySelectorAll('.cm-line')].map((line) => line.textContent)).toEqual([
          'first',
          '  second'
        ])
      );

      outdent.click();
      await vi.waitFor(() =>
        expect([...editor.querySelectorAll('.cm-line')].map((line) => line.textContent)).toEqual([
          'first',
          'second'
        ])
      );
      indent.click();
      outdent.click();
      await vi.waitFor(() =>
        expect([...editor.querySelectorAll('.cm-line')].map((line) => line.textContent)).toEqual([
          'first',
          'second'
        ])
      );
      outdent.click();
      await vi.waitFor(() =>
        expect([...editor.querySelectorAll('.cm-line')].map((line) => line.textContent)).toEqual([
          'first',
          'second'
        ])
      );
    });

    it('lets Tab leave the Markdown composer and Shift+Tab return', async () => {
      const { container } = await renderMessageComposer({ roomId: 'markdown-tab-focus' });
      const editor = await findEditor(container);

      await typeEditorKeys(editor, 'Unchanged draft');
      await userEvent.keyboard('{Tab}');

      expect(document.activeElement).toBe(q(container, 'button[aria-label="Attach file"]'));
      await userEvent.keyboard('{Shift>}{Tab}{/Shift}');
      expect(document.activeElement).toBe(editor);
      expect(editor.textContent).toBe('Unchanged draft');
    });

    it('moves mention highlights with arrows before confirming with Tab', async () => {
      roomStateMock.members = [roomMember('alice'), roomMember('alicia')];
      const { container } = await renderMessageComposer({ roomId: 'markdown-tab-mention' });
      const editor = await findEditor(container);
      await typeEditorKeys(editor, '@ali');
      await vi.waitFor(() =>
        expect(container.querySelector('[data-testid="mention-autocomplete"]')).toBeTruthy()
      );

      await userEvent.keyboard('{ArrowDown}');
      await vi.waitFor(() => expect(editor.textContent).toBe('@ali'));
      expect(container.querySelector('.menu-item-active')?.textContent).toContain('@alicia');
      expect(document.activeElement).toBe(editor);
      await userEvent.keyboard('{ArrowDown}');
      expect(container.querySelector('.menu-item-active')?.textContent).toContain('@alice');
      await userEvent.keyboard('{Tab}');
      await vi.waitFor(() => expect(editor.textContent).toBe('@alice '));
      expect(document.activeElement).toBe(editor);
      expect(mutationMock).not.toHaveBeenCalled();
    });

    it('updates an open mention picker on deactivation and reactivation', async () => {
      roomStateMock.members = [roomMember('alice'), roomMember('alicia')];
      const { container } = await renderMessageComposer({ roomId: 'markdown-live-mention' });
      const editor = await findEditor(container);
      await typeEditorKeys(editor, '@ali');
      const handles = () =>
        [...container.querySelectorAll('[data-testid="mention-autocomplete"] bdi[dir="ltr"]')].map(
          (element) => element.textContent
        );
      await vi.waitFor(() => expect(handles()).toEqual(['@alice', '@alicia']));
      deactivatedMentionUserId = roomMember('alice').id;
      await vi.waitFor(() => expect(handles()).toEqual(['@alicia']));
      deactivatedMentionUserId = '';
      await vi.waitFor(() => expect(handles()).toEqual(['@alice', '@alicia']));
    });

    it('navigates mentions in their priority order and confirms with Tab', async () => {
      roomStateMock.members = [roomMember('alice'), roomMember('alicia')];
      const { container } = await renderMessageComposer({
        roomId: 'markdown-priority-mention',
        mentionPriorityUserIds: new Set([roomMember('alicia').id])
      });
      const editor = await findEditor(container);
      await typeEditorKeys(editor, '@ali');
      await vi.waitFor(() =>
        expect(container.querySelector('[data-testid="mention-autocomplete"]')).toBeTruthy()
      );

      const handles = [
        ...container.querySelectorAll('[data-testid="mention-autocomplete"] bdi[dir="ltr"]')
      ].map((element) => element.textContent);
      expect(handles).toEqual(['@alicia', '@alice']);

      await userEvent.keyboard('{ArrowDown}');
      expect(editor.textContent).toBe('@ali');
      expect(container.querySelector('.menu-item-active')?.textContent).toContain('@alice');
      await userEvent.keyboard('{Tab}');
      await vi.waitFor(() => expect(editor.textContent).toBe('@alice '));
    });

    it.each(['Tab', 'Enter'])(
      'wraps and confirms with %s when search returns the same members',
      async (key) => {
        roomStateMock.members = [roomMember('alice'), roomMember('alicia')];
        const search = deferred<RoomMember[]>();
        mentionSearchMock.mockReturnValue(search.promise);
        const { container } = await renderMessageComposer({ roomId: 'mention-wrap-after-search' });
        const editor = await findEditor(container);
        await typeEditorKeys(editor, '@ali');
        await vi.waitFor(() => expect(mentionSearchMock).toHaveBeenCalledWith('ali'));
        await userEvent.keyboard('{ArrowDown}');
        await vi.waitFor(() =>
          expect(container.querySelector('.menu-item-active')?.textContent).toContain('@alicia')
        );

        // Even when every result is already loaded, the popup receives a new list.
        search.resolve(roomStateMock.members);
        await search.promise;
        await tick();
        await userEvent.keyboard(`{ArrowDown}{${key}}`);
        await vi.waitFor(() => expect(editor.textContent).toBe('@alice '));
        expect(mutationMock).not.toHaveBeenCalled();
      }
    );

    it('keeps the chosen mention when search results arrive before it is confirmed', async () => {
      roomStateMock.members = [roomMember('alice'), roomMember('alicia')];
      const search = deferred<RoomMember[]>();
      mentionSearchMock.mockReturnValue(search.promise);
      const { container } = await renderMessageComposer({ roomId: 'mention-late-search' });
      const editor = await findEditor(container);
      await typeEditorKeys(editor, '@ali');
      await vi.waitFor(() => expect(mentionSearchMock).toHaveBeenCalledWith('ali'));
      const active = () => container.querySelector('.menu-item-active')?.textContent;
      await vi.waitFor(() => expect(active()).toContain('@alice'));
      await userEvent.keyboard('{ArrowDown}');
      expect(active()).toContain('@alicia');

      search.resolve([roomMember('alice'), roomMember('alicia'), roomMember('alina')]);
      await vi.waitFor(() =>
        expect(
          container.querySelector('[data-testid="mention-autocomplete"]')?.textContent
        ).toContain('@alina')
      );
      expect(active()).toContain('@alicia');
      await userEvent.keyboard('{Tab}');
      await vi.waitFor(() => expect(editor.textContent).toBe('@alicia '));
    });

    it('completes mentions before Enter can submit Markdown', async () => {
      roomStateMock.members = [roomMember('alice')];
      const { container, roomId } = await renderMessageComposer({ roomId: 'markdown-mention' });
      const editor = await findEditor(container);
      await typeEditorKeys(editor, '@ali');
      await vi.waitFor(() =>
        expect(container.querySelector('[data-testid="mention-autocomplete"]')).toBeTruthy()
      );

      await pressEditorKey(editor, 'Enter');
      await vi.waitFor(() => expect(editor.textContent).toBe('@alice '));
      expect(mutationMock).not.toHaveBeenCalled();
      await pressEditorKey(editor, 'Enter', { ctrlKey: true });

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({ roomId, body: '@alice' });
    });

    it('keeps loaded room members in mention results when server search returns other matches', async () => {
      roomStateMock.members = [roomMember('ping')];
      mentionSearchMock.mockResolvedValue([roomMember('ping-helper')]);
      const { container } = await renderMessageComposer({ roomId: 'mention-loaded-member' });
      const editor = await findEditor(container);

      await typeEditorLiteralText(editor, '@ping');
      await vi.waitFor(() => expect(mentionSearchMock).toHaveBeenCalledWith('ping'));
      await vi.waitFor(() =>
        expect(
          container.querySelector('[data-testid="mention-autocomplete"]')?.textContent
        ).toContain('@ping-helper')
      );
      const handles = [
        ...container.querySelectorAll('[data-testid="mention-autocomplete"] bdi')
      ].map((element) => element.textContent);
      expect(handles).toContain('@ping');
    });

    it('completes emoji before Enter can submit Markdown', async () => {
      const { container, roomId } = await renderMessageComposer({ roomId: 'markdown-emoji' });
      const editor = await findEditor(container);
      await typeEditorKeys(editor, ':fire');
      await vi.waitFor(() =>
        expect(
          [...container.querySelectorAll('button')].some((button) =>
            button.textContent?.includes(':fire:')
          )
        ).toBe(true)
      );

      await pressEditorKey(editor, 'Enter');
      await vi.waitFor(() => expect(editor.textContent).toMatch(/^\p{Extended_Pictographic} $/u));
      expect(mutationMock).not.toHaveBeenCalled();
      const completedEmoji = editor.textContent!.trim();
      await pressEditorKey(editor, 'Enter', { ctrlKey: true });

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: completedEmoji
      });
    });

    it('preserves the draft while switching editor implementations', async () => {
      const { container } = await renderMessageComposer({ roomId: 'markdown-switch' });
      let editor = await findEditor(container);
      await typeEditorKeys(editor, '+ **kept** draft');

      userPreferences.composerEditor = 'visual';
      await vi.waitFor(() => expect(q(container, '[data-composer-editor="visual"]')).toBeTruthy());
      expect(q(container, '[data-composer-editor="markdown"]')).toBeNull();
      editor = await findEditor(container);
      await expect.element(editor).toMatchTextContent('+ kept draft');

      userPreferences.composerEditor = 'markdown';
      await vi.waitFor(() =>
        expect(q(container, '[data-composer-editor="markdown"]')).toBeTruthy()
      );
      expect(q(container, '[data-composer-editor="visual"]')).toBeNull();
      editor = await findEditor(container);
      await expect.element(editor).toMatchTextContent('+ **kept** draft');
    });

    it.each([
      ['markdown', 'visual'],
      ['visual', 'markdown']
    ] as const)(
      'keeps attachment preparation active when switching from %s to %s',
      async (from, to) => {
        userPreferences.composerEditor = from;
        const pending = deferred<File[]>();
        prepareFilesMock.mockReturnValueOnce(pending.promise);
        const { container } = await renderMessageComposer({ roomId: 'preparation-editor-switch' });
        await findEditor(container);
        const file = selectFirstAttachment(q(container, 'input[type="file"]') as HTMLInputElement);
        await vi.waitFor(() => expect(prepareFilesMock).toHaveBeenCalledOnce());

        userPreferences.composerEditor = to;
        await vi.waitFor(() => expect(q(container, `[data-composer-editor="${to}"]`)).toBeTruthy());
        await findEditor(container);
        pending.resolve([file]);

        await expect.poll(() => q(container, 'img')).toBeTruthy();
        expect(prepareFilesMock).toHaveBeenCalledOnce();
      }
    );

    it('preserves editable footnotes when switching modes and sending the message', async () => {
      const { container } = await renderMessageComposer({ roomId: 'footnote-switch' });
      let editor = await findEditor(container);
      await typeEditorKeys(editor, 'Message[[^note].{Enter}{Enter}[[^note]: A short note.');
      userPreferences.composerEditor = 'visual';
      await vi.waitFor(() => expect(q(container, '.composer-footnote')).toBeTruthy());
      await userEvent.click(q(container, '.composer-footnote-ref')!);
      await userEvent.keyboard('Edited ');
      userPreferences.composerEditor = 'markdown';
      await vi.waitFor(() =>
        expect(q(container, '[data-composer-editor="markdown"]')).toBeTruthy()
      );
      editor = await findEditor(container);
      await expect.element(editor).toMatchTextContent('[^note]: Edited A short note.');
      await userEvent.click(q(container, 'button[aria-label="Send: Send message"]')!);
      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      const body = mutationMock.mock.calls[0][1].input.body;
      expect(body).toContain('Message[^note].');
      expect(body).toContain('[^note]: Edited A short note.');
      expect(await renderMarkdown(body)).toContain('class="footnote-item"');
    });

    it('uses normal newlines and Ctrl+Enter to send', async () => {
      const { container, roomId } = await renderMessageComposer({ roomId: 'markdown-shortcut' });
      const editor = await findEditor(container);
      await typeEditorKeys(editor, 'first');
      await pressEditorKey(editor, 'Enter');
      await userEvent.type(editor, 'second');

      expect(mutationMock).not.toHaveBeenCalled();
      await expect.element(editor).toMatchTextContent('firstsecond');
      await pressEditorKey(editor, 'Enter', { ctrlKey: true });

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: 'first\nsecond'
      });
    });

    it('uses Ctrl+Enter for normal Markdown continuation when Return sends', async () => {
      userPreferences.composerSendMode = 'enter';
      const { container, roomId } = await renderMessageComposer({ roomId: 'markdown-enter-send' });
      const editor = await findEditor(container);
      await typeEditorKeys(editor, '- first');
      await pressEditorKey(editor, 'Enter', { ctrlKey: true });
      await userEvent.type(editor, 'second');

      expect(mutationMock).not.toHaveBeenCalled();
      await vi.waitFor(() => expect(editor.querySelectorAll('.cm-line')).toHaveLength(2));
      expect([...editor.querySelectorAll('.cm-line')].map((line) => line.textContent)).toEqual([
        '- first',
        '- second'
      ]);

      await pressEditorKey(editor, 'Enter');
      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: '- first\n- second'
      });
    });

    it('preserves Markdown while editing and supports nested reply quotes', async () => {
      roomStateMock.editState.eventId = 'markdown-edit';
      roomStateMock.editState.originalBody = '**bold** source';
      let composerApi: MessageComposerApi | null = null;
      const { container } = await renderMessageComposer({
        roomId: 'markdown-edit-room',
        onReady: (api) => (composerApi = api)
      });
      const editor = await findEditor(container);
      await expect.element(editor).toMatchTextContent('**bold** source');
      await vi.waitFor(() => expect(composerApi).not.toBeNull());

      composerApi!.insertQuote([{ quoteDepth: 1, text: 'nested' }]);
      await expect.element(editor).toMatchTextContent('> > nested');
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(updateMessageConnectMock).toHaveBeenCalledOnce());
      expect(updateMessageConnectMock).toHaveBeenCalledWith({
        roomId: expect.any(String),
        eventId: 'markdown-edit',
        body: '**bold** source\n\n> > nested'
      });
    });

    it('keeps attachments, link previews, slow mode, and focus editor-independent', async () => {
      fetchLinkPreviewConnectMock.mockResolvedValueOnce({
        previewToken: 'preview-token',
        url: 'https://example.com',
        title: 'Example',
        description: null,
        imageUrl: null,
        imageAssetId: null,
        siteName: null,
        embedType: null,
        embedId: null
      });
      const readyApis: MessageComposerApi[] = [];
      const { container } = await renderMessageComposer({
        roomId: 'markdown-shared-features',
        slowModeSeconds: 30,
        onReady: (api) => readyApis.push(api)
      });
      const editor = await findEditor(container);
      await typeEditorKeys(editor, 'https://example.com');
      selectFirstAttachment(q(container, 'input[type="file"]') as HTMLInputElement);
      await vi.waitFor(() => expect(q(container, 'img')).toBeTruthy());
      await vi.waitFor(() => expect(readyApis).toHaveLength(1));
      readyApis[0]!.focus();

      await vi.waitFor(() => expect(document.activeElement).toBe(editor));
      await expect
        .element(q(container, '[data-testid="slow-mode-status"]'))
        .not.toBeInTheDocument();
      await vi.waitFor(() => expect(fetchLinkPreviewConnectMock).toHaveBeenCalled());
      await vi.waitFor(() => expect(container.textContent).toContain('Example'));
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();
      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        body: 'https://example.com',
        linkPreviewToken: 'preview-token'
      });
    });
  });

  // Keep the browser's real animation frames for focus and selection.
  function usePreviewTimers() {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
  }

  async function advancePreviewDebounce() {
    // Let the editor effect schedule detection before crossing the 500 ms debounce.
    await tick();
    await vi.advanceTimersByTimeAsync(600);
  }

  describe('angle-bracket link preview suppression', () => {
    beforeEach(usePreviewTimers);

    it('suppresses previews and posts the autolink from the visual editor', async () => {
      const body = '<https://example.com/visual';
      const { container, roomId } = await renderMessageComposer({ roomId: 'visual-autolink' });
      const editor = await findEditor(container);

      await typeEditorLiteralText(editor, body);
      await advancePreviewDebounce();

      expect(fetchLinkPreviewConnectMock).not.toHaveBeenCalled();
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();
      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body,
        linkPreviewToken: null
      });
    });

    it('suppresses previews and posts the autolink from the Markdown editor', async () => {
      userPreferences.composerEditor = 'markdown';
      const body = '<https://example.com/markdown';
      const { container, roomId } = await renderMessageComposer({ roomId: 'markdown-autolink' });
      const editor = await findEditor(container);

      await typeEditorKeys(editor, body);
      await advancePreviewDebounce();

      expect(fetchLinkPreviewConnectMock).not.toHaveBeenCalled();
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();
      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body,
        linkPreviewToken: null
      });
    });
  });

  describe('Slow Mode', () => {
    it('shows only the waiting status, not ready or bypassed status', async () => {
      const ready = await renderMessageComposer({ roomId: 'room-ready', slowModeSeconds: 30 });
      await expect
        .element(q(ready.container, '[data-testid="slow-mode-status"]'))
        .not.toBeInTheDocument();

      const nextPostAt = new Date(Date.now() + 65_000).toISOString();
      const waiting = await renderMessageComposer({
        roomId: 'room-waiting',
        slowModeSeconds: 120,
        slowModeNextPostAt: nextPostAt
      });
      await expect
        .element(q(waiting.container, '[data-testid="slow-mode-status"]'))
        .toMatchTextContent('1:05');

      const bypassed = await renderMessageComposer({
        roomId: 'room-bypassed',
        slowModeSeconds: 60,
        slowModeNextPostAt: nextPostAt,
        slowModeBypassed: true
      });
      await expect
        .element(q(bypassed.container, '[data-testid="slow-mode-status"]'))
        .not.toBeInTheDocument();
    });

    it.each([
      { animations: 'enabled', reducedMotion: false },
      { animations: 'automatic', reducedMotion: true },
      { animations: 'disabled', reducedMotion: true }
    ] as const)(
      'highlights a blocked send and preserves the draft (animations: $animations)',
      async ({ animations, reducedMotion }) => {
        userPreferences.animations = animations;
        vi.spyOn(userPreferences, 'reducedMotion', 'get').mockReturnValue(reducedMotion);
        const { container } = await renderMessageComposer({
          roomId: 'room-waiting-draft',
          slowModeSeconds: 30,
          slowModeNextPostAt: new Date(Date.now() + 30_000).toISOString()
        });
        const editor = await findEditor(container);
        await typeInEditor(editor, 'preserve this draft');

        await expect.element(q(container, 'button[aria-label="Send: Send message"]')).toBeEnabled();
        const draftHtml = editor.innerHTML;
        await pressEditorKey(editor, 'Enter', { ctrlKey: true });

        const badge = q(container, '[data-testid="slow-mode-status"]');
        if (!badge) throw new Error('Missing cooldown badge');
        const animation = badge.getAnimations()[0];
        expect(animation).toBeDefined();
        const frames = (animation.effect as KeyframeEffect).getKeyframes();
        expect(frames.some((frame) => frame.transform === 'translateX(-3px)')).toBe(!reducedMotion);
        expect(animation.effect!.getTiming().duration).toBe(300);
        (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();
        expect(badge.getAnimations()).toEqual([animation]);
        animation.pause();
        animation.finish();
        await animation.finished;
        editor.dispatchEvent(
          new KeyboardEvent('keydown', { key: 'Enter', ctrlKey: true, repeat: true, bubbles: true })
        );
        expect(badge.getAnimations()).toHaveLength(0);
        (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).focus();
        (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();
        expect(badge.getAnimations()).toHaveLength(1);
        await expect.element(editor).toHaveFocus();

        expect(createMessageConnectMock).not.toHaveBeenCalled();
        await expect.element(editor).toMatchTextContent('preserve this draft');
        expect(editor.innerHTML).toBe(draftHtml);
      }
    );

    it('starts an optimistic countdown from the successful event timestamp', async () => {
      const createdAt = new Date(Date.now()).toISOString();
      createMessageConnectMock.mockResolvedValueOnce({
        event: { ...postedMessageEvent('slow-message'), createdAt }
      });
      const { container } = await renderMessageComposer({
        roomId: 'room-optimistic',
        slowModeSeconds: 30
      });
      const editor = await findEditor(container);
      await typeInEditor(editor, 'first message');
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() =>
        expect(q(container, '[data-testid="slow-mode-status"]')?.textContent).toContain('0:30')
      );
    });

    it('does not include the age of an idle composer in the optimistic countdown', async () => {
      vi.useFakeTimers({ toFake: ['Date'] });
      vi.setSystemTime(new Date('2026-08-11T12:00:00.000Z'));
      const onMessageSent = vi.fn();
      const { container } = await renderMessageComposer({
        roomId: 'room-long-lived',
        slowModeSeconds: 30,
        onMessageSent
      });
      const editor = await findEditor(container);
      await typeInEditor(editor, 'message after leaving the room open');

      vi.setSystemTime(new Date('2026-08-11T12:05:00.000Z'));
      const createdAt = new Date().toISOString();
      createMessageConnectMock.mockResolvedValueOnce({
        event: { ...postedMessageEvent('slow-message'), createdAt }
      });
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(onMessageSent).toHaveBeenCalledOnce());
      await tick();
      expect(q(container, '[data-testid="slow-mode-status"]')?.textContent).toContain('0:30');
    });

    it('preserves the draft and shows a Slow Mode error after a server race', async () => {
      createMessageConnectMock.mockRejectedValueOnce(
        new ConnectError('slow mode active', Code.ResourceExhausted)
      );
      const { container } = await renderMessageComposer({
        roomId: 'room-race',
        slowModeSeconds: 30
      });
      const editor = await findEditor(container);
      await typeInEditor(editor, 'cross-tab draft');
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() =>
        expect(getToasts().some((entry) => entry.message.includes('Slow Mode is active'))).toBe(
          true
        )
      );
      await expect.element(editor).toMatchTextContent('cross-tab draft');
    });

    it('allows editing an existing message during the cooldown', async () => {
      roomStateMock.editState.eventId = 'message-to-edit';
      roomStateMock.editState.originalBody = 'existing body';
      const { container } = await renderMessageComposer({
        roomId: 'room-editing',
        slowModeSeconds: 30,
        slowModeNextPostAt: new Date(Date.now() + 30_000).toISOString()
      });
      await findEditor(container);

      await expect
        .element(q(container, 'button[aria-label="Send: Send message"]'))
        .not.toBeDisabled();
    });
  });

  describe('file input configuration', () => {
    it('allows selecting any file type', async () => {
      const { container } = await renderMessageComposer({ roomId: 'room_456' });

      await expect.element(q(container, 'input[type="file"]')).not.toHaveAttribute('accept');
    });

    it('stages selected document files', async () => {
      const { container } = await renderMessageComposer({ roomId: 'room_456' });
      const input = q(container, 'input[type="file"]') as HTMLInputElement;

      selectFiles(input, [new File(['document'], 'report.pdf', { type: 'application/pdf' })]);

      await expect
        .poll(() => q(container, '[data-testid="file-attachment-preview"]')?.textContent)
        .toBe('pdf');
    });

    it('allows multiple file selection', async () => {
      const { container } = await renderMessageComposer({ roomId: 'room_456' });

      await expect.element(q(container, 'input[type="file"]')).toHaveAttribute('multiple');
    });

    it('rejects selected video files when video processing is disabled', async () => {
      const { container } = await renderMessageComposer({ roomId: 'room_456' });
      const input = q(container, 'input[type="file"]') as HTMLInputElement;

      selectFiles(input, [new File(['video'], 'clip.mp4', { type: 'video/mp4' })]);

      expect(getToasts().map((t) => t.message)).toContain(
        'Video uploads are disabled on this server.'
      );
      expect(q(container, '[data-testid="video-attachment-preview"]')).toBeNull();
    });

    it('stages selected video files when video processing is enabled', async () => {
      testServerInfo().videoProcessingEnabled = true;
      const { container } = await renderMessageComposer({ roomId: 'room_456' });
      const input = q(container, 'input[type="file"]') as HTMLInputElement;

      selectFiles(input, [new File(['video'], 'clip.mp4', { type: 'video/mp4' })]);

      await expect
        .poll(() => q(container, '[data-testid="video-attachment-preview"]'))
        .toBeTruthy();
    });

    it('shows selected files in consistently sized cards with their file size', async () => {
      const { container } = await renderMessageComposer({ roomId: 'room_456' });
      const input = q(container, 'input[type="file"]') as HTMLInputElement;

      selectFiles(input, [
        new File([new Uint8Array(2 * 1024)], 'a-long-filename-that-needs-truncating.png', {
          type: 'image/png'
        })
      ]);

      await expect
        .poll(() => q(container, '[data-testid="composer-attachment-preview"]'))
        .toBeTruthy();
      const preview = q(container, '[data-testid="composer-attachment-preview"]')!;
      expect(preview.className).toContain('w-72');
      expect(preview.querySelector('img')?.parentElement?.className).toContain('w-12');
      await expect.element(preview).toMatchTextContent('2 KB');
    });

    it('rejects selected files over the server upload size limit', async () => {
      testServerInfo().maxUploadSize = 1;
      const { container } = await renderMessageComposer({ roomId: 'room_456' });
      const input = q(container, 'input[type="file"]') as HTMLInputElement;

      selectFiles(input, [
        new File([new Uint8Array([1, 2])], 'too-large.png', { type: 'image/png' })
      ]);

      expect(
        getToasts()
          .map((t) => t.message)
          .join('\n')
      ).toContain('too-large.png is too large');
      expect(q(container, 'img')).toBeNull();
      expect(prepareFilesMock).not.toHaveBeenCalled();
    });
  });

  describe('initial state', () => {
    it('publishes its API after initial synchronization and republishes it to replacement callbacks', async () => {
      const firstReady = vi.fn((api: MessageComposerApi) => {
        void api.addFiles([imageFile('ready.png')]);
      });
      const secondReady = vi.fn();
      const rendered = await renderMessageComposer(
        { roomId: 'room-ready', onReady: firstReady },
        { exactRoomId: true }
      );

      await findEditor(rendered.container);
      await vi.waitFor(() => expect(firstReady).toHaveBeenCalledOnce());
      await expect.element(rendered.container).toMatchTextContent('ready.png');

      await rendered.rerender({ roomId: 'room-ready', onReady: secondReady });

      await vi.waitFor(() => expect(secondReady).toHaveBeenCalledOnce());
    });

    it('fulfils an API focus request made before the editor is ready', async () => {
      const { container } = await renderMessageComposer({
        roomId: 'room-focus-on-ready',
        autoFocus: false,
        onReady: (api) => api.focus()
      });

      await expect.element(await findEditor(container)).toHaveFocus();
    });

    it('editor is editable initially', async () => {
      const { container } = await renderMessageComposer({ roomId: 'room_456' });

      await expect.element(await findEditor(container)).toHaveAttribute('contenteditable', 'true');
    });

    it('attachment button is not disabled initially', async () => {
      const { container } = await renderMessageComposer({ roomId: 'room_456' });

      await expect.element(q(container, 'button[title="Attach file"]')).not.toBeDisabled();
    });

    it('does not show file preview area initially', async () => {
      const { container } = await renderMessageComposer({ roomId: 'room_456' });

      // File preview should only appear when files are selected
      const previewImages = container.querySelectorAll('img');
      expect(previewImages.length).toBe(0);
    });
  });

  describe('send button', () => {
    describe.each(['visual', 'markdown'] as const)('%s post-send focus', (kind) => {
      it.each([
        ['keyboard', 'thread'],
        ['button', 'thread'],
        ['keyboard', 'room'],
        ['button', 'room']
      ] as const)(
        'keeps composer focus while sending with the %s in a %s',
        async (method, destination) => {
          userPreferences.composerEditor = kind;
          userPreferences.composerSendMode = 'enter';
          const pendingSend = deferred<{ event: ReturnType<typeof postedMessageEvent> }>();
          createMessageConnectMock.mockReturnValueOnce(pendingSend.promise);
          const onEscape = vi.fn();
          const { container } = await renderMessageComposer({
            onEscape: destination === 'thread' ? onEscape : undefined,
            roomId: 'focus-room',
            inThread: destination === 'thread' ? 'focus-thread' : undefined
          });
          const editor = await findEditor(
            container,
            destination === 'thread' ? 'thread-reply-input' : 'message-input'
          );
          await userEvent.click(editor);
          await userEvent.keyboard('First reply');
          if (method === 'keyboard') {
            await userEvent.keyboard('{Enter}');
          } else {
            await userEvent.click(q(container, 'button[aria-label="Send: Send message"]')!);
          }
          // Removing contenteditable would close the on-screen keyboard.
          await expect.element(editor).toHaveAttribute('aria-readonly', 'true');
          await expect.element(editor).toHaveAttribute('contenteditable', 'true');
          await expect.element(editor).toHaveFocus();
          await userEvent.keyboard('Ignored{Backspace}{Escape}');
          await expect.element(editor).toMatchTextContent('First reply');
          if (destination === 'thread') expect(onEscape).toHaveBeenCalledOnce();
          expect(editor.textContent).not.toContain('Ignored');
          pendingSend.resolve({
            event: postedMessageEvent(
              'reply',
              'focus-room',
              destination === 'thread' ? 'focus-thread' : null
            )
          });

          await expect.element(editor).not.toHaveAttribute('aria-readonly');
          await expect.element(editor).toHaveFocus();
          await userEvent.keyboard('Next reply');
          await expect.element(editor).toMatchTextContent('Next reply');
          expect(editor.textContent).not.toContain('First reply');
        }
      );

      it.each(['switch thread', 'unmount', 'disable'] as const)(
        'does not restore focus after %s during submission',
        async (change) => {
          userPreferences.composerEditor = kind;
          const pendingSend = deferred<{ event: ReturnType<typeof postedMessageEvent> }>();
          createMessageConnectMock.mockReturnValueOnce(pendingSend.promise);
          const rendered = await renderMessageComposer({
            roomId: 'focus-room',
            inThread: 'focus-thread',
            // Isolate post-send focus from initial focus for a new destination.
            autoFocus: false
          });
          const editor = await findEditor(rendered.container, 'thread-reply-input');
          await userEvent.click(editor);
          await userEvent.keyboard('Delayed reply');
          await userEvent.click(q(rendered.container, 'button[aria-label="Send: Send message"]')!);
          await expect.element(editor).toHaveAttribute('aria-readonly', 'true');
          const outside = document.createElement('button');
          outside.textContent = 'Outside composer';
          document.body.append(outside);
          try {
            if (change === 'switch thread') {
              await rendered.rerender({ inThread: 'another-thread' });
            } else if (change === 'unmount') {
              await rendered.unmount();
            } else {
              await rendered.rerender({ canPost: false });
            }
            await settleEditorFocus();
            await userEvent.click(outside);
            pendingSend.resolve({
              event: postedMessageEvent('reply', 'focus-room', 'focus-thread')
            });
            await settleEditorFocus();
            await expect.element(outside).toHaveFocus();
          } finally {
            outside.remove();
          }
        }
      );
    });

    it('renders the send button', async () => {
      const { container } = await renderMessageComposer({ roomId: 'room_456' });

      await expect
        .element(q(container, 'button[aria-label="Send: Send message"]'))
        .toBeInTheDocument();
    });

    it('send button is disabled when input is empty', async () => {
      const { container } = await renderMessageComposer({ roomId: 'room_456' });

      await expect.element(q(container, 'button[aria-label="Send: Send message"]')).toBeDisabled();
    });

    it('send button has paper plane icon', async () => {
      const { container } = await renderMessageComposer({ roomId: 'room_456' });

      const sendButton = q(container, 'button[aria-label="Send: Send message"]');
      const icon = sendButton?.querySelector('[class~="icon-[uil--telegram-alt]"]');
      expect(icon).not.toBeNull();
    });

    it('makes the composer read-only and shows per-file upload progress while sending', async () => {
      const pendingSend = deferred<{ event: ReturnType<typeof postedMessageEvent> | null }>();
      let submittedInput!: CreateMessageInput;
      createMessageConnectMock.mockImplementationOnce((input) => {
        submittedInput = input;
        return pendingSend.promise;
      });
      const { container } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);
      const file = selectFirstAttachment(q(container, 'input[type="file"]') as HTMLInputElement);
      await typeInEditor(editor, 'large upload');
      const progressSlot = q(container, '[data-testid="attachment-upload-progress"]');

      await expect.element(progressSlot).toHaveClass('invisible');
      expect(progressSlot?.getAttribute('role')).toBeNull();

      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await expect.element(editor).toHaveAttribute('aria-readonly', 'true');
      await expect.element(q(container, `button[aria-label="Remove ${file.name}"]`)).toBeDisabled();
      await expect.element(container).toMatchTextContent('Preparing…');

      submittedInput.onAttachmentUploadUpdate?.({
        file,
        phase: 'uploading',
        committedBytes: 1,
        totalBytes: 4
      });

      await expect.element(container).toMatchTextContent('25% uploaded');
      await expect
        .element(q(container, `[role="progressbar"][aria-label="${file.name}"]`))
        .toHaveAttribute('aria-valuenow', '25');
      await expect.element(progressSlot).not.toHaveClass('invisible');

      submittedInput.onAttachmentUploadUpdate?.({ file, phase: 'uploaded' });
      await expect.element(container).toMatchTextContent('Uploaded');

      pendingSend.resolve({ event: postedMessageEvent() });
      await vi.waitFor(() => expect(q(container, 'img')).toBeNull());
    });

    it('does not clear the next room draft when an earlier room send completes', async () => {
      const pendingSend = deferred<{ event: ReturnType<typeof postedMessageEvent> | null }>();
      const onMessageSent = vi.fn();
      createMessageConnectMock.mockReturnValueOnce(pendingSend.promise);
      const rendered = await renderMessageComposer(
        { roomId: 'room-uploading', onMessageSent },
        { exactRoomId: true }
      );
      const editor = await findEditor(rendered.container);
      selectFirstAttachment(
        q(rendered.container, 'input[type="file"]') as HTMLInputElement,
        imageFile('room-a.png')
      );
      await typeInEditor(editor, 'room A message');
      (
        q(rendered.container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement
      ).click();
      await vi.waitFor(() => expect(createMessageConnectMock).toHaveBeenCalledOnce());

      sessionStorage.setItem('chatto:draft:room-next', 'room B draft');
      await rendered.rerender({ roomId: 'room-next', onMessageSent });
      await expect.element(editor).toMatchTextContent('room B draft');

      pendingSend.resolve({ event: postedMessageEvent('msg-a', 'room-uploading') });

      await expect.element(editor).toMatchTextContent('room B draft');
      expect(sessionStorage.getItem('chatto:draft:room-next')).toBe('room B draft');
      expect(onMessageSent).not.toHaveBeenCalled();
      await vi.waitFor(() =>
        expect(sessionStorage.getItem('chatto:draft:room-uploading')).toBeNull()
      );
    });

    it('ignores externally added files while a send is in flight', async () => {
      const pendingSend = deferred<{ event: ReturnType<typeof postedMessageEvent> | null }>();
      const readyApis: MessageComposerApi[] = [];
      createMessageConnectMock.mockReturnValueOnce(pendingSend.promise);
      const { container } = await renderMessageComposer({
        roomId: 'room_456',
        onReady: (api) => readyApis.push(api)
      });
      const editor = await findEditor(container);
      selectFirstAttachment(q(container, 'input[type="file"]') as HTMLInputElement);
      await typeInEditor(editor, 'sending');
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();
      await vi.waitFor(() => expect(createMessageConnectMock).toHaveBeenCalledOnce());

      await readyApis.at(-1)!.addFiles([imageFile('late.png')]);

      expect(prepareFilesMock).toHaveBeenCalledOnce();
      expect(container.textContent).not.toContain('late.png');
      pendingSend.resolve({ event: postedMessageEvent() });
    });

    it('has no adaptive composer mode or visual ring state', async () => {
      const { container } = await renderMessageComposer({ roomId: 'room_456' });
      await findEditor(container);
      const surface = q(container, '[data-testid="composer-input-surface"]');
      expect(surface).not.toHaveAttribute('data-composer-mode');
      expect(surface).not.toHaveClass('composer-mode-surface');
    });

    it('does not show a send shortcut hint', async () => {
      const { container } = await renderMessageComposer({ roomId: 'room_456' });
      await findEditor(container);
      const toolbar = q(container, '[data-testid="composer-action-toolbar"]');
      expect(toolbar?.textContent).not.toMatch(/to send/i);
      expect(toolbar?.querySelector('[title*="to send"]')).toBeNull();
    });

    it('treats an empty block element as sendable composer content', async () => {
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeEditorLiteralText(editor, '- ');
      await vi.waitFor(() => expect(editor.querySelector('ul li')).toBeTruthy());

      await expect
        .element(q(container, 'button[aria-label="Send: Send message"]'))
        .not.toBeDisabled();

      await pressEditorKey(editor, 'Enter', { ctrlKey: true });

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: '- '
      });
    });
  });

  describe('pasted attachments', () => {
    it('ignores pasted files when uploads are not allowed', async () => {
      const { container } = await renderMessageComposer({ roomId: 'room_456', canAttach: false });
      const editor = await findEditor(container);

      pasteFile(editor, imageFile());

      expect(prepareFilesMock).not.toHaveBeenCalled();
      expect(q(container, 'img')).toBeNull();
    });

    it('ignores externally added files when uploads are not allowed', async () => {
      const readyApis: MessageComposerApi[] = [];
      const { container } = await renderMessageComposer({
        roomId: 'room_456',
        canAttach: false,
        onReady: (api) => {
          readyApis.push(api);
        }
      });

      await findEditor(container);
      expect(readyApis).not.toHaveLength(0);
      await readyApis.at(-1)!.addFiles([imageFile()]);

      expect(prepareFilesMock).not.toHaveBeenCalled();
      expect(q(container, 'img')).toBeNull();
    });

    it('disables sending typed text while a pasted image is preparing', async () => {
      const file = imageFile();
      const pendingPreparation = deferred<File[]>();
      prepareFilesMock.mockReturnValueOnce(pendingPreparation.promise);
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      pasteFile(editor, file);
      await typeInEditor(editor, 'message with image');
      const sendButton = q(
        container,
        'button[aria-label="Send: Send message"]'
      )! as HTMLButtonElement;
      await expect.element(sendButton).toBeDisabled();

      editor.dispatchEvent(
        new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true })
      );
      expect(mutationMock).not.toHaveBeenCalled();

      pendingPreparation.resolve([file]);

      await expect.element(sendButton).not.toBeDisabled();
      sendButton.click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: 'message with image',
        attachments: [file]
      });
    });

    it('disables image-only send until a pasted image preview appears', async () => {
      const file = imageFile();
      const pendingPreparation = deferred<File[]>();
      prepareFilesMock.mockReturnValueOnce(pendingPreparation.promise);
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);
      const sendButton = q(
        container,
        'button[aria-label="Send: Send message"]'
      )! as HTMLButtonElement;

      pasteFile(editor, file);
      await expect.element(sendButton).toBeDisabled();
      sendButton.click();

      expect(mutationMock).not.toHaveBeenCalled();

      pendingPreparation.resolve([file]);

      await expect.element(sendButton).not.toBeDisabled();
      sendButton.click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: '',
        attachments: [file]
      });
    });

    it('clears disabled send state when pasted image preparation fails', async () => {
      const pendingPreparation = deferred<File[]>();
      prepareFilesMock.mockReturnValueOnce(pendingPreparation.promise);
      const { container } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);
      const sendButton = q(
        container,
        'button[aria-label="Send: Send message"]'
      )! as HTMLButtonElement;

      pasteFile(editor, imageFile());
      await expect.element(sendButton).toBeDisabled();
      sendButton.click();

      pendingPreparation.reject(new Error('prepare failed'));

      await vi.waitFor(() => expect(mutationMock).not.toHaveBeenCalled());
      await expect.element(sendButton).toBeDisabled();
      expect(container.querySelector('.sending')).toBeNull();
    });
  });

  describe('draft lifecycle', () => {
    // Append tests disable autofocus and place the caret explicitly. DOM focus alone
    // can leave it at the start until TipTap's delayed autofocus runs.
    it('renders saved markdown drafts as rich editor content', async () => {
      sessionStorage.setItem(
        'chatto:draft:room_markdown_draft',
        '**bold**\n\n```ts\nconst answer = 42;\n```'
      );

      const { container } = await renderMessageComposer(
        { roomId: 'room_markdown_draft' },
        { exactRoomId: true }
      );

      const editor = await findEditor(container);
      await vi.waitFor(() => expect(editor.querySelector('strong')?.textContent).toBe('bold'));
      await vi.waitFor(() =>
        expect(editor.querySelector('pre code')?.textContent).toContain('const answer = 42;')
      );
    });

    it('loads and persists a room text draft in sessionStorage', async () => {
      sessionStorage.setItem('chatto:draft:room_draft', 'saved draft');

      const { container } = await renderMessageComposer(
        { roomId: 'room_draft' },
        { exactRoomId: true }
      );
      const editor = await findEditor(container);

      await expect.element(editor).toMatchTextContent('saved draft');

      await typeInEditor(editor, 'saved draft + more');

      await vi.waitFor(() =>
        expect(sessionStorage.getItem('chatto:draft:room_draft')).toBe('saved draft + more')
      );
    });

    it('preserves literal HTML-looking text when restoring a draft', async () => {
      const body = '<script>alert(1)</script> & <b>bold?</b>';
      const editedBody = `${body}!`;
      sessionStorage.setItem('chatto:draft:room_html_draft', body);

      const { container } = await renderMessageComposer(
        { roomId: 'room_html_draft', autoFocus: false },
        { exactRoomId: true }
      );
      const editor = await findEditor(container);

      await expect.element(editor).toMatchTextContent(body);
      await placeCaretAtEditorEnd(editor);
      document.execCommand('insertText', false, '!');

      await vi.waitFor(() =>
        expect(sessionStorage.getItem('chatto:draft:room_html_draft')).toBe(editedBody)
      );
    });

    it('keeps underscores and backslashes when restoring a Visual draft', async () => {
      const body = '@chatto_bot \\o/ ¯\\_(ツ)_/¯';
      sessionStorage.setItem('chatto:draft:room_literal_draft', body);
      const { container } = await renderMessageComposer(
        { roomId: 'room_literal_draft', autoFocus: false },
        { exactRoomId: true }
      );
      const editor = await findEditor(container);

      await expect.element(editor).toMatchTextContent(body);
      await placeCaretAtEditorEnd(editor);
      document.execCommand('insertText', false, '!');

      await vi.waitFor(() =>
        expect(sessionStorage.getItem('chatto:draft:room_literal_draft')).toBe(`${body}!`)
      );
    });

    it('preserves literal entity-looking text when restoring a draft', async () => {
      const body = 'AT&amp;T &gt; MCI';
      const editedBody = `${body}!`;
      sessionStorage.setItem('chatto:draft:room_entity_draft', body);

      const { container } = await renderMessageComposer(
        { roomId: 'room_entity_draft', autoFocus: false },
        { exactRoomId: true }
      );
      const editor = await findEditor(container);

      await expect.element(editor).toMatchTextContent(body);
      await placeCaretAtEditorEnd(editor);
      document.execCommand('insertText', false, '!');

      await vi.waitFor(() =>
        expect(sessionStorage.getItem('chatto:draft:room_entity_draft')).toBe(editedBody)
      );
    });

    it('preserves literal less-than entities when restoring a draft', async () => {
      const body = '&lt;x&gt;';
      const editedBody = `${body}!`;
      sessionStorage.setItem('chatto:draft:room_less_than_entity_draft', body);

      const { container } = await renderMessageComposer(
        { roomId: 'room_less_than_entity_draft', autoFocus: false },
        { exactRoomId: true }
      );
      const editor = await findEditor(container);

      await expect.element(editor).toMatchTextContent(body);
      await placeCaretAtEditorEnd(editor);
      document.execCommand('insertText', false, '!');

      await vi.waitFor(() =>
        expect(sessionStorage.getItem('chatto:draft:room_less_than_entity_draft')).toBe(editedBody)
      );
    });

    it('preserves ampersands in restored markdown link URLs', async () => {
      const body = '[search](https://example.com/?a=1&b=2)';
      const editedBody = '[search](https://example.com/?a=1&b=3)';
      sessionStorage.setItem('chatto:draft:room_link_draft', body);

      const { container } = await renderMessageComposer(
        { roomId: 'room_link_draft' },
        { exactRoomId: true }
      );
      const editor = await findEditor(container);

      await vi.waitFor(() => {
        const link = editor.querySelector('a');
        expect(link?.textContent).toBe('search');
        expect(link?.getAttribute('href')).toBe('https://example.com/?a=1&b=2');
      });

      const hrefInput = q(container, 'input[aria-label="Link URL"]') as HTMLInputElement;
      await expect.element(hrefInput).toHaveValue('https://example.com/?a=1&b=2');
      await changeInputValue(hrefInput, 'https://example.com/?a=1&b=3');

      await vi.waitFor(() =>
        expect(sessionStorage.getItem('chatto:draft:room_link_draft')).toBe(editedBody)
      );
    });

    it('preserves literal HTML-looking text in restored indented code blocks', async () => {
      sessionStorage.setItem('chatto:draft:room_indented_code_draft', '    <b>x</b>');

      const { container } = await renderMessageComposer(
        { roomId: 'room_indented_code_draft', autoFocus: false },
        { exactRoomId: true }
      );
      const editor = await findEditor(container);

      await vi.waitFor(() => {
        expect(editor.querySelector('pre code')?.textContent).toBe('<b>x</b>');
        expect(editor.querySelector('pre + p')).toBeTruthy();
      });

      // The editor boundary can resolve inside the code block. Type in the
      // trailing paragraph that TipTap adds after it.
      editor.focus();
      const paragraph = editor.querySelector('pre + p')!;
      window.getSelection()!.collapse(paragraph, 0);
      document.execCommand('insertText', false, '!');

      await vi.waitFor(() => {
        const draft = sessionStorage.getItem('chatto:draft:room_indented_code_draft') ?? '';
        expect(draft).toContain('<b>x</b>');
        expect(draft).toMatch(/!$/);
        expect(draft).not.toContain('&lt;b>x&lt;/b>');
      });
    });

    it('escapes indented paragraph continuation lines as normal markdown text', async () => {
      const body = 'before\n    <b>x</b>';
      sessionStorage.setItem('chatto:draft:room_indented_continuation_draft', body);

      const { container } = await renderMessageComposer(
        { roomId: 'room_indented_continuation_draft', autoFocus: false },
        { exactRoomId: true }
      );
      const editor = await findEditor(container);

      await expect.element(editor).toMatchTextContent('before <b>x</b>');
      expect(editor.querySelector('strong')).toBeNull();
      await placeCaretAtEditorEnd(editor);
      document.execCommand('insertText', false, '!');

      await vi.waitFor(() => {
        const draft = sessionStorage.getItem('chatto:draft:room_indented_continuation_draft') ?? '';
        expect(draft).toContain('    <b>x</b>!');
        expect(draft).not.toContain('**x**');
      });
    });

    it('encodes an unmatched backtick while preserving its literal text', async () => {
      const body = '` <b>literal</b>';
      const editedBody = `${body}!`;
      const serializedBody = editedBody.replace('`', '&#96;');
      sessionStorage.setItem('chatto:draft:room_unmatched_backtick_draft', body);

      const { container } = await renderMessageComposer(
        { roomId: 'room_unmatched_backtick_draft', autoFocus: false },
        { exactRoomId: true }
      );
      const editor = await findEditor(container);

      await expect.element(editor).toMatchTextContent(body);
      await placeCaretAtEditorEnd(editor);
      document.execCommand('insertText', false, '!');

      await vi.waitFor(() =>
        expect(sessionStorage.getItem('chatto:draft:room_unmatched_backtick_draft')).toBe(
          serializedBody
        )
      );
    });

    it('does not escape code after a non-closing fence marker line', async () => {
      const body = '```md\n``` not a closing fence\n<b>code</b>\n```';
      sessionStorage.setItem('chatto:draft:room_non_closing_fence_draft', body);

      const { container } = await renderMessageComposer(
        { roomId: 'room_non_closing_fence_draft' },
        { exactRoomId: true }
      );
      const editor = await findEditor(container);

      await vi.waitFor(() =>
        expect(editor.querySelector('pre code')?.textContent).toBe(
          '``` not a closing fence\n<b>code</b>'
        )
      );
    });

    it('does not escape code inside blockquoted fenced code blocks', async () => {
      const body = '> ```\n> <b>x</b>\n> ```';
      sessionStorage.setItem('chatto:draft:room_blockquoted_fence_draft', body);

      const { container } = await renderMessageComposer(
        { roomId: 'room_blockquoted_fence_draft' },
        { exactRoomId: true }
      );
      const editor = await findEditor(container);

      await vi.waitFor(() =>
        expect(editor.querySelector('pre code')?.textContent).toBe('<b>x</b>')
      );
    });

    it('does not escape multiline inline code spans', async () => {
      const body = '`<b>\n</b>`';
      sessionStorage.setItem('chatto:draft:room_multiline_inline_code_draft', body);

      const { container } = await renderMessageComposer(
        { roomId: 'room_multiline_inline_code_draft' },
        { exactRoomId: true }
      );
      const editor = await findEditor(container);

      await vi.waitFor(() => expect(editor.querySelector('code')?.textContent).toContain('<b>'));
      expect(editor.querySelector('code')?.textContent).toContain('</b>');
    });

    it('encodes an unmatched closing bracket without creating a link', async () => {
      const body = 'not a link](<b>x</b>)';
      const editedBody = `${body}!`;
      const serializedBody = editedBody.replace(']', '&#93;');
      sessionStorage.setItem('chatto:draft:room_fake_link_draft', body);

      const { container } = await renderMessageComposer(
        { roomId: 'room_fake_link_draft', autoFocus: false },
        { exactRoomId: true }
      );
      const editor = await findEditor(container);

      await expect.element(editor).toMatchTextContent(body);
      expect(editor.querySelector('strong')).toBeNull();
      await placeCaretAtEditorEnd(editor);
      document.execCommand('insertText', false, '!');

      await vi.waitFor(() =>
        expect(sessionStorage.getItem('chatto:draft:room_fake_link_draft')).toBe(serializedBody)
      );
    });

    it('restores markdown autolinks with ampersands intact', async () => {
      const body = '<https://example.com/?a=1&b=2>';
      sessionStorage.setItem('chatto:draft:room_autolink_text_draft', body);

      const { container } = await renderMessageComposer(
        { roomId: 'room_autolink_text_draft' },
        { exactRoomId: true }
      );
      const editor = await findEditor(container);

      await vi.waitFor(() =>
        expect(editor.querySelector('a')?.getAttribute('href')).toBe('https://example.com/?a=1&b=2')
      );
    });

    it('uses a separate thread draft key', async () => {
      sessionStorage.setItem('chatto:draft:room_draft', 'room draft');
      sessionStorage.setItem('chatto:draft:room_draft:thread:msg_root', 'thread draft');

      const { container } = await renderMessageComposer(
        { roomId: 'room_draft', inThread: 'msg_root' },
        { exactRoomId: true }
      );

      await expect
        .element(await findEditor(container, 'thread-reply-input'))
        .toMatchTextContent('thread draft');
      expect(sessionStorage.getItem('chatto:draft:room_draft')).toBe('room draft');
    });

    it('clears the active text draft after a successful send', async () => {
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeInEditor(editor, 'send and clear draft');
      await vi.waitFor(() =>
        expect(sessionStorage.getItem(`chatto:draft:${roomId}`)).toBe('send and clear draft')
      );

      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      await vi.waitFor(() => expect(sessionStorage.getItem(`chatto:draft:${roomId}`)).toBeNull());
    });
  });

  describe('edit mode transitions', () => {
    describe.each(['visual', 'markdown'] as const)('%s post-edit focus', (kind) => {
      it.each([
        ['keyboard', 'thread'],
        ['button', 'thread'],
        ['keyboard', 'room'],
        ['button', 'room']
      ] as const)(
        'keeps composer focus while saving with the %s in a %s',
        async (method, destination) => {
          userPreferences.composerEditor = kind;
          userPreferences.composerSendMode = 'enter';
          const pendingEdit = deferred<boolean>();
          updateMessageConnectMock.mockReturnValueOnce(pendingEdit.promise);
          const editState = new EditState();
          roomStateMock.reactiveEditState = editState;
          editState.startEdit('focus-edit', 'Original message');
          const { container } = await renderMessageComposer({
            roomId: 'focus-room',
            inThread: destination === 'thread' ? 'focus-thread' : undefined
          });
          const editor = await findEditor(
            container,
            destination === 'thread' ? 'thread-reply-input' : 'message-input'
          );
          await expect.element(editor).toMatchTextContent('Original message');
          await userEvent.click(editor);
          await userEvent.keyboard(' updated');
          if (method === 'keyboard') {
            await userEvent.keyboard('{Enter}');
          } else {
            await userEvent.click(q(container, 'button[aria-label="Send: Send message"]')!);
          }
          await expect.element(editor).toHaveAttribute('aria-readonly', 'true');
          await expect.element(editor).toHaveFocus();
          await userEvent.keyboard('{Escape}');
          expect(editState.eventId).toBe('focus-edit');
          pendingEdit.resolve(true);

          await expect.element(editor).not.toHaveAttribute('aria-readonly');
          await expect.element(editor).toHaveFocus();
          expect(editState.eventId).toBeNull();
          await userEvent.keyboard('Next message');
          await expect.element(editor).toMatchTextContent('Next message');
          expect(editor.textContent).not.toContain('Original message');
        }
      );

      it.each(['room', 'thread'] as const)(
        'does not steal focus or clear the next draft after switching %s during an edit save',
        async (destination) => {
          userPreferences.composerEditor = kind;
          const pendingEdit = deferred<boolean>();
          updateMessageConnectMock.mockReturnValueOnce(pendingEdit.promise);
          const editState = new EditState();
          roomStateMock.reactiveEditState = editState;
          editState.startEdit('delayed-edit', 'Original message');
          const rendered = await renderMessageComposer(
            { roomId: 'focus-room', inThread: 'focus-thread', autoFocus: false },
            { exactRoomId: true }
          );
          const editor = await findEditor(rendered.container, 'thread-reply-input');
          await expect.element(editor).toMatchTextContent('Original message');
          await userEvent.click(q(rendered.container, 'button[aria-label="Send: Send message"]')!);
          await expect.element(editor).toHaveAttribute('aria-readonly', 'true');
          const outside = document.createElement('button');
          outside.textContent = 'Outside composer';
          document.body.append(outside);
          try {
            const nextDraftKey =
              destination === 'room'
                ? 'chatto:draft:another-room:thread:focus-thread'
                : 'chatto:draft:focus-room:thread:another-thread';
            sessionStorage.setItem(nextDraftKey, 'Next draft');
            await rendered.rerender(
              destination === 'room' ? { roomId: 'another-room' } : { inThread: 'another-thread' }
            );
            await expect.element(editor).toMatchTextContent('Next draft');
            await settleEditorFocus();
            await userEvent.click(outside);
            pendingEdit.resolve(true);
            await expect.element(editor).not.toHaveAttribute('aria-readonly');
            await settleEditorFocus();
            await expect.element(outside).toHaveFocus();
            await expect.element(editor).toMatchTextContent('Next draft');
            expect(sessionStorage.getItem(nextDraftKey)).toBe('Next draft');
          } finally {
            outside.remove();
          }
        }
      );
    });

    it('adds an echo to an image-only thread reply without replacing its body', async () => {
      roomStateMock.editState.eventId = 'evt_image_reply';
      roomStateMock.editState.threadRootEventId = 'evt_root';
      roomStateMock.editState.canAddChannelEcho = true;
      const { container } = await renderMessageComposer({
        roomId: 'room_456',
        inThread: 'evt_root'
      });
      const editor = await findEditor(container, 'thread-reply-input');
      const toggle = q(container, 'button[aria-label="Echo: Also send to channel"]')!;

      await expect.element(editor).toHaveTextContent('');
      await expect.element(toggle).toHaveAttribute('aria-pressed', 'false');
      await userEvent.click(toggle);
      await userEvent.click(q(container, 'button[aria-label="Send: Send message"]')!);

      await vi.waitFor(() => expect(updateMessageConnectMock).toHaveBeenCalledOnce());
      expect(updateMessageConnectMock).toHaveBeenCalledWith({
        roomId: expect.any(String),
        eventId: 'evt_image_reply',
        alsoSendToChannel: true
      });
    });

    it('removes an echo from an image-only thread reply without replacing its body', async () => {
      roomStateMock.editState.eventId = 'evt_image_reply';
      roomStateMock.editState.threadRootEventId = 'evt_root';
      roomStateMock.editState.channelEchoEventId = 'evt_echo';
      roomStateMock.editState.canRemoveChannelEcho = true;
      const { container } = await renderMessageComposer({
        roomId: 'room_456',
        inThread: 'evt_root'
      });
      const toggle = q(container, 'button[aria-label="Echo: Also send to channel"]')!;

      await findEditor(container, 'thread-reply-input');
      await expect.element(toggle).toHaveAttribute('aria-pressed', 'true');
      await userEvent.click(toggle);
      await userEvent.click(q(container, 'button[aria-label="Send: Send message"]')!);

      await vi.waitFor(() => expect(updateMessageConnectMock).toHaveBeenCalledOnce());
      expect(updateMessageConnectMock).toHaveBeenCalledWith({
        roomId: expect.any(String),
        eventId: 'evt_image_reply',
        alsoSendToChannel: false
      });
    });

    it.each([true, false])(
      'omits unchanged echo state during a text edit (echoed: %s)',
      async (echoed) => {
        roomStateMock.editState.eventId = 'evt_reply';
        roomStateMock.editState.originalBody = 'original reply';
        roomStateMock.editState.threadRootEventId = 'evt_root';
        roomStateMock.editState.channelEchoEventId = echoed ? 'evt_echo' : null;
        roomStateMock.editState.canAddChannelEcho = !echoed;
        roomStateMock.editState.canRemoveChannelEcho = echoed;
        const { container } = await renderMessageComposer({
          roomId: 'room_456',
          inThread: 'evt_root'
        });
        const editor = await findEditor(container, 'thread-reply-input');

        await typeInEditor(editor, 'edited reply');
        await userEvent.click(q(container, 'button[aria-label="Send: Send message"]')!);

        await vi.waitFor(() => expect(updateMessageConnectMock).toHaveBeenCalledOnce());
        expect(updateMessageConnectMock).toHaveBeenCalledWith({
          roomId: expect.any(String),
          eventId: 'evt_reply',
          body: 'edited reply'
        });
      }
    );

    it('hides the echo toggle when an existing echo cannot be removed', async () => {
      roomStateMock.editState.eventId = 'evt_reply';
      roomStateMock.editState.originalBody = 'original reply';
      roomStateMock.editState.threadRootEventId = 'evt_root';
      roomStateMock.editState.channelEchoEventId = 'evt_echo';
      const { container } = await renderMessageComposer({
        roomId: 'room_456',
        inThread: 'evt_root'
      });
      await findEditor(container, 'thread-reply-input');

      expect(q(container, 'button[aria-label="Echo: Also send to channel"]')).toBeNull();
    });

    it('omits echo state after a moderator clears and restores the checkbox', async () => {
      roomStateMock.editState.eventId = 'evt_reply';
      roomStateMock.editState.originalBody = 'original reply';
      roomStateMock.editState.threadRootEventId = 'evt_root';
      roomStateMock.editState.channelEchoEventId = 'evt_echo';
      roomStateMock.editState.canRemoveChannelEcho = true;
      const { container } = await renderMessageComposer({
        roomId: 'room_456',
        inThread: 'evt_root'
      });
      const editor = await findEditor(container, 'thread-reply-input');
      const toggle = q(container, 'button[aria-label="Echo: Also send to channel"]')!;

      await userEvent.click(toggle);
      await userEvent.click(toggle);
      await typeInEditor(editor, 'edited reply');
      await userEvent.click(q(container, 'button[aria-label="Send: Send message"]')!);

      await vi.waitFor(() => expect(updateMessageConnectMock).toHaveBeenCalledOnce());
      expect(updateMessageConnectMock).toHaveBeenCalledWith({
        roomId: expect.any(String),
        eventId: 'evt_reply',
        body: 'edited reply'
      });
    });

    it('rejects an empty image-only edit when the echo state is unchanged', async () => {
      roomStateMock.editState.eventId = 'evt_image_reply';
      roomStateMock.editState.threadRootEventId = 'evt_root';
      roomStateMock.editState.canAddChannelEcho = true;
      const { container } = await renderMessageComposer({
        roomId: 'room_456',
        inThread: 'evt_root'
      });

      await findEditor(container, 'thread-reply-input');
      await userEvent.click(q(container, 'button[aria-label="Send: Send message"]')!);

      expect(updateMessageConnectMock).not.toHaveBeenCalled();
      expect(getToasts().map(({ message }) => message)).toContain('Message cannot be empty');
    });

    it('rejects clearing a text reply even when its echo state changes', async () => {
      roomStateMock.editState.eventId = 'evt_text_reply';
      roomStateMock.editState.originalBody = 'original body';
      roomStateMock.editState.threadRootEventId = 'evt_root';
      roomStateMock.editState.canAddChannelEcho = true;
      const { container } = await renderMessageComposer({
        roomId: 'room_456',
        inThread: 'evt_root'
      });
      const editor = await findEditor(container, 'thread-reply-input');

      await expect.element(editor).toMatchTextContent('original body');
      await typeInEditor(editor, '');
      await userEvent.click(q(container, 'button[aria-label="Echo: Also send to channel"]')!);
      await userEvent.click(q(container, 'button[aria-label="Send: Send message"]')!);

      expect(updateMessageConnectMock).not.toHaveBeenCalled();
      expect(getToasts().map(({ message }) => message)).toContain('Message cannot be empty');
    });

    it('renders input status on the input edge without the disabled dimming', async () => {
      const inputStatus = createRawSnippet(() => ({
        render: () => '<div data-testid="input-status">Typing</div>'
      }));
      const { container } = await renderMessageComposer({
        roomId: 'room_456',
        canPost: false,
        inputStatus
      });

      const status = await vi.waitFor(() => {
        const element = q(container, '[data-testid="input-status"]');
        expect(element).not.toBeNull();
        return element!;
      });
      const surface = q(container, '[data-testid="composer-input-surface"]')!;

      expect(surface).toHaveClass('opacity-50');
      expect(surface.contains(status)).toBe(false);
      expect(status.closest('.opacity-50')).toBeNull();
      const bounds = status.getBoundingClientRect();
      const inputBounds = surface.getBoundingClientRect();
      expect(bounds.top).toBeLessThan(inputBounds.top);
      expect(bounds.bottom).toBeGreaterThan(inputBounds.top);
      expect(bounds.right).toBeLessThanOrEqual(inputBounds.right);
    });

    it('keeps an existing message editable when new posting is unavailable', async () => {
      roomStateMock.editState.eventId = 'evt_historical_thread_edit';
      roomStateMock.editState.originalBody = 'historical reply';
      const { container } = await renderMessageComposer({ roomId: 'room_456', canPost: false });
      const editor = await findEditor(container);

      await expect.element(editor).toHaveAttribute('contenteditable', 'true');
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(updateMessageConnectMock).toHaveBeenCalledOnce());
      expect(updateMessageConnectMock).toHaveBeenCalledWith({
        roomId: expect.any(String),
        eventId: 'evt_historical_thread_edit',
        body: 'historical reply'
      });
    });

    it('does not start editing on ArrowUp while a message sends', async () => {
      const pendingSend = deferred<{ event: ReturnType<typeof postedMessageEvent> | null }>();
      createMessageConnectMock.mockReturnValueOnce(pendingSend.promise);
      roomStateMock.lastEditableMessage.getLastEditableMessage.mockReturnValue({
        eventId: 'evt_last',
        body: 'last message'
      });
      const { container } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);
      selectFirstAttachment(q(container, 'input[type="file"]') as HTMLInputElement);
      await expect.poll(() => q(container, 'img')).toBeTruthy();
      await userEvent.click(q(container, 'button[aria-label="Send: Send message"]')!);
      await expect.element(editor).toHaveAttribute('aria-readonly', 'true');

      await pressEditorKey(editor, 'ArrowUp');

      expect(roomStateMock.editState.startEdit).not.toHaveBeenCalled();
      pendingSend.resolve({ event: postedMessageEvent() });
      await expect.element(editor).not.toHaveAttribute('aria-readonly');
    });

    it('does not start editing on ArrowUp when no editable message is available', async () => {
      const { container } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await pressEditorKey(editor, 'ArrowUp');

      expect(roomStateMock.lastEditableMessage.getLastEditableMessage).toHaveBeenCalledOnce();
      expect(roomStateMock.editState.startEdit).not.toHaveBeenCalled();
      await expect.element(editor).toHaveTextContent('');
    });

    it('prefills edit text, hides attachment controls, and cancels on Escape', async () => {
      roomStateMock.editState.eventId = 'evt_edit';
      roomStateMock.editState.originalBody = 'original body';
      const { container } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await expect.element(editor).toMatchTextContent('original body');
      expect(q(container, 'button[title="Attach file"]')).toBeNull();

      await pressEditorKey(editor, 'Escape');

      expect(roomStateMock.editState.cancelEdit).toHaveBeenCalledOnce();
      expect(mutationMock).not.toHaveBeenCalled();
      expect(updateMessageConnectMock).not.toHaveBeenCalled();
    });

    it('cancels an active reply on Escape before handing Escape to the owner', async () => {
      const onEscape = vi.fn();
      roomStateMock.replyState!.startReply('evt_reply', 'Reply target', 'excerpt');
      const { container } = await renderMessageComposer({ roomId: 'room_456', onEscape });
      const editor = await findEditor(container);

      await pressEditorKey(editor, 'Escape');

      expect(roomStateMock.replyState!.messageEventId).toBeNull();
      expect(onEscape).not.toHaveBeenCalled();

      await pressEditorKey(editor, 'Escape');
      expect(onEscape).toHaveBeenCalledOnce();
    });

    it('cancels a reply from its context strip without clearing the draft', async () => {
      roomStateMock.replyState!.startReply('evt_reply', 'Reply target', 'excerpt');
      const { container } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);
      await typeInEditor(editor, 'Keep this draft');
      const indicator = q(container, '[data-testid="reply-indicator"]')!;
      expect(q(container, '[data-testid="composer-input-surface"]')?.contains(indicator)).toBe(
        true
      );
      await userEvent.click(indicator.querySelector('button[aria-label="Cancel"]')!);

      expect(roomStateMock.replyState!.messageEventId).toBeNull();
      await expect.element(editor).toMatchTextContent('Keep this draft');
      expect(mutationMock).not.toHaveBeenCalled();
    });

    it('cancels an edit from its context strip without saving changes', async () => {
      const editState = new EditState();
      roomStateMock.reactiveEditState = editState;
      const { container } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);
      editState.startEdit('evt_edit', 'Original message');
      await expect.element(editor).toMatchTextContent('Original message');
      const indicator = q(container, '[data-testid="edit-indicator"]')!;
      expect(q(container, '[data-testid="composer-input-surface"]')?.contains(indicator)).toBe(
        true
      );
      await userEvent.click(indicator.querySelector('button[aria-label="Cancel"]')!);

      await expect.element(editor).toHaveTextContent('');
      expect(editState.eventId).toBeNull();
      expect(updateMessageConnectMock).not.toHaveBeenCalled();
    });

    it('cancels an edit and restores the next room draft when the room changes', async () => {
      const editState = new EditState();
      roomStateMock.reactiveEditState = editState;
      editState.startEdit('evt_edit', 'original body');
      const rendered = await renderMessageComposer(
        { roomId: 'edit-scope-a' },
        { exactRoomId: true }
      );
      const editor = await findEditor(rendered.container);
      await expect.element(editor).toMatchTextContent('original body');

      sessionStorage.setItem('chatto:draft:edit-scope-b', 'room B draft');
      await rendered.rerender({ roomId: 'edit-scope-b' });

      await expect.element(editor).toMatchTextContent('room B draft');
      expect(editState.eventId).toBeNull();
      expect(sessionStorage.getItem('chatto:draft:edit-scope-b')).toBe('room B draft');
      expect(sessionStorage.getItem('chatto:draft:edit-scope-a')).toBeNull();
    });

    it('cancels a thread edit and restores the next thread draft when the thread changes', async () => {
      const editState = new EditState();
      roomStateMock.reactiveEditState = editState;
      editState.startEdit('evt_thread_edit', 'thread reply', { threadRootEventId: 'root-a' });
      const rendered = await renderMessageComposer(
        { roomId: 'edit-scope-thread', inThread: 'root-a' },
        { exactRoomId: true }
      );
      const editor = await findEditor(rendered.container, 'thread-reply-input');
      await expect.element(editor).toMatchTextContent('thread reply');

      sessionStorage.setItem('chatto:draft:edit-scope-thread:thread:root-b', 'thread B draft');
      await rendered.rerender({ inThread: 'root-b' });

      await expect.element(editor).toMatchTextContent('thread B draft');
      expect(editState.eventId).toBeNull();
      expect(sessionStorage.getItem('chatto:draft:edit-scope-thread:thread:root-b')).toBe(
        'thread B draft'
      );
    });

    it('keeps the next room draft when a cancelled edit finishes saving', async () => {
      const pendingEdit = deferred<boolean>();
      updateMessageConnectMock.mockReturnValueOnce(pendingEdit.promise);
      const editState = new EditState();
      roomStateMock.reactiveEditState = editState;
      editState.startEdit('evt_slow_edit', 'original body');
      const rendered = await renderMessageComposer(
        { roomId: 'edit-scope-slow-a' },
        { exactRoomId: true }
      );
      const editor = await findEditor(rendered.container);
      await expect.element(editor).toMatchTextContent('original body');
      await userEvent.click(q(rendered.container, 'button[aria-label="Send: Send message"]')!);
      await vi.waitFor(() => expect(updateMessageConnectMock).toHaveBeenCalledOnce());

      sessionStorage.setItem('chatto:draft:edit-scope-slow-b', 'room B draft');
      await rendered.rerender({ roomId: 'edit-scope-slow-b' });
      await expect.element(editor).toMatchTextContent('room B draft');
      pendingEdit.resolve(true);

      await expect.element(editor).toHaveAttribute('contenteditable', 'true');
      await expect.element(editor).toMatchTextContent('room B draft');
      expect(sessionStorage.getItem('chatto:draft:edit-scope-slow-b')).toBe('room B draft');
    });

    it('closes mention autocomplete when cancelling an edit', async () => {
      roomStateMock.members = [roomMember('golden_fox07')];
      roomStateMock.editState.eventId = 'evt_edit';
      roomStateMock.editState.originalBody = 'original body';
      const { container } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeEditorLiteralText(editor, '@gold');
      await vi.waitFor(() =>
        expect(container.querySelector('[data-testid="mention-autocomplete"]')).toBeTruthy()
      );

      const cancelButton = q(container, 'button[aria-label="Cancel"]');
      expect(cancelButton).toBeTruthy();
      cancelButton!.click();

      expect(roomStateMock.editState.cancelEdit).toHaveBeenCalledOnce();
      await vi.waitFor(() =>
        expect(container.querySelector('[data-testid="mention-autocomplete"]')).toBeNull()
      );
    });

    it('closes mention autocomplete after saving an edit', async () => {
      roomStateMock.members = [roomMember('golden_fox07')];
      roomStateMock.editState.eventId = 'evt_edit';
      roomStateMock.editState.originalBody = 'original body';
      const { container } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeEditorLiteralText(editor, '@gold');
      await vi.waitFor(() =>
        expect(container.querySelector('[data-testid="mention-autocomplete"]')).toBeTruthy()
      );
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(updateMessageConnectMock).toHaveBeenCalledOnce());
      expect(updateMessageConnectMock).toHaveBeenCalledWith({
        roomId: expect.any(String),
        eventId: 'evt_edit',
        body: '@gold'
      });
      await vi.waitFor(() =>
        expect(container.querySelector('[data-testid="mention-autocomplete"]')).toBeNull()
      );
    });

    it('saves literal backslashes in a Visual message edit', async () => {
      roomStateMock.editState.eventId = 'evt_literal_edit';
      roomStateMock.editState.originalBody = 'before \\o/';
      const { container } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await expect.element(editor).toMatchTextContent('before \\o/');
      await placeCaretAtEditorEnd(editor);
      document.execCommand('insertText', false, '!');
      await expect.element(editor).toMatchTextContent('before \\o/!');
      await tick();
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(updateMessageConnectMock).toHaveBeenCalledOnce());
      expect(updateMessageConnectMock).toHaveBeenCalledWith({
        roomId: expect.any(String),
        eventId: 'evt_literal_edit',
        body: 'before \\o/!'
      });
    });

    it('sends a plain text edit with Ctrl+Enter', async () => {
      roomStateMock.editState.eventId = 'evt_edit';
      roomStateMock.editState.originalBody = 'original body';
      const { container } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await vi.waitFor(() => expect(editor.textContent).toBe('original body'));
      expect(container.textContent).not.toMatch(/(?:Cmd|Ctrl)\+Return to Send/);
      await pressEditorKey(editor, 'Enter', { ctrlKey: true });

      await vi.waitFor(() => expect(updateMessageConnectMock).toHaveBeenCalledOnce());
      expect(updateMessageConnectMock).toHaveBeenCalledWith({
        roomId: expect.any(String),
        eventId: 'evt_edit',
        body: 'original body'
      });
    });

    it('uses normal Enter and Ctrl+Enter to send while editing', async () => {
      roomStateMock.editState.eventId = 'evt_edit';
      roomStateMock.editState.originalBody = 'original body';
      const { container } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await vi.waitFor(() => expect(editor.textContent).toBe('original body'));
      await pressEditorKey(editor, 'Enter');
      expect(mutationMock).not.toHaveBeenCalled();
      expect(updateMessageConnectMock).not.toHaveBeenCalled();
      await vi.waitFor(() => expect(editor.querySelectorAll(':scope > p')).toHaveLength(2));

      await pressEditorKey(editor, 'Enter', { ctrlKey: true });

      await vi.waitFor(() => expect(updateMessageConnectMock).toHaveBeenCalledOnce());
      expect(updateMessageConnectMock).toHaveBeenCalledWith({
        roomId: expect.any(String),
        eventId: 'evt_edit',
        body: 'original body'
      });
    });

    it('preserves literal HTML-looking text when restoring and saving an edit', async () => {
      const body = '<script>alert(1)</script> & <b>bold?</b> &#45;';
      const editedBody = `${body}!`;
      roomStateMock.editState.eventId = 'evt_edit';
      roomStateMock.editState.originalBody = body;
      const { container } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await expect.element(editor).toMatchTextContent(body);
      await placeCaretAtEditorEnd(editor);
      document.execCommand('insertText', false, '!');
      await vi.waitFor(() => expect(editor.textContent).toBe(editedBody));

      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(updateMessageConnectMock).toHaveBeenCalledOnce());
      expect(updateMessageConnectMock).toHaveBeenCalledWith({
        roomId: expect.any(String),
        eventId: 'evt_edit',
        body: editedBody
      });
    });

    it('preserves a labelled channel link across repeated edit and save cycles', async () => {
      const url = 'https://chat.chatto.run/chat/-/REEi0LIuxqwQl3F';
      let body = `[#announcements](${url})`;

      for (let cycle = 1; cycle <= 3; cycle += 1) {
        const eventId = `evt_channel_link_${cycle}`;
        roomStateMock.editState.eventId = eventId;
        roomStateMock.editState.originalBody = body;
        const rendered = await renderMessageComposer({ roomId: 'room_456' });
        const editor = await findEditor(rendered.container);

        await vi.waitFor(() => {
          const link = editor.querySelector('a');
          expect(link?.textContent).toBe('#announcements');
          expect(link?.getAttribute('href')).toBe(url);
        });
        await placeCaretAtEditorEnd(editor);
        document.execCommand('insertText', false, '!');
        const editedBody = `${body}!`;
        await vi.waitFor(() =>
          expect(editor.textContent).toBe(`#announcements${'!'.repeat(cycle)}`)
        );

        (
          q(rendered.container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement
        ).click();

        await vi.waitFor(() => expect(updateMessageConnectMock).toHaveBeenCalledOnce());
        expect(updateMessageConnectMock).toHaveBeenCalledWith({
          roomId: expect.any(String),
          eventId,
          body: editedBody
        });

        body = editedBody;
        await rendered.unmount();
        updateMessageConnectMock.mockClear();
      }
    });

    it('keeps an existing GFM table renderable after editing and saving', async () => {
      const body = '| Name | Role |\n| --- | --- |\n| Ada | Admin |';
      roomStateMock.editState.eventId = 'evt_table';
      roomStateMock.editState.originalBody = body;
      const { container } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await expect.element(editor).toMatchTextContent('| Name | Role |');
      await placeCaretAtEditorEnd(editor);
      document.execCommand('insertText', false, '!');
      await vi.waitFor(() => expect(editor.textContent).toContain('| Ada | Admin |!'));

      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(updateMessageConnectMock).toHaveBeenCalledOnce());
      const submittedBody = updateMessageConnectMock.mock.calls[0][0].body as string;
      expect(updateMessageConnectMock).toHaveBeenCalledWith({
        roomId: expect.any(String),
        eventId: 'evt_table',
        body: submittedBody
      });
      expect(submittedBody).toBe(`${body}!`);
      expect(await renderMarkdown(submittedBody)).toContain('<table>');
    });

    it('clears staged attachments when edit mode is active at mount', async () => {
      const roomId = 'room_edit_attachments';
      const firstRender = await renderMessageComposer(
        { roomId },
        {
          exactRoomId: true
        }
      );
      const file = selectFirstAttachment(
        q(firstRender.container, 'input[type="file"]') as HTMLInputElement
      );
      await expect.poll(() => q(firstRender.container, 'img')).toBeTruthy();
      await firstRender.unmount();

      // Stash an attachment draft for the same room, then mount directly into edit mode.
      // The composer should discard attachments because editMessage only supports text.
      roomStateMock.editState.eventId = 'evt_edit';
      roomStateMock.editState.originalBody = 'editable';
      const { container } = await renderMessageComposer(
        { roomId },
        {
          exactRoomId: true
        }
      );
      expect(q(container, 'button[title="Attach file"]')).toBeNull();
      expect(file.name).toBe('paste.png');
      expect(q(container, 'img')).toBeNull();
    });

    it('converts a new typed code fence after an edited terminal code block', async () => {
      roomStateMock.editState.eventId = 'evt_edit';
      roomStateMock.editState.originalBody = '```ts\nconst existing = true;\n```';
      const { container } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await vi.waitFor(() => expect(editor.querySelectorAll('pre code')).toHaveLength(1));
      await placeCaretAtEditorEnd(editor);
      await insertEditorLiteralText(editor, '```js ');

      await vi.waitFor(() => expect(editor.querySelectorAll('pre code')).toHaveLength(2));
      document.execCommand('insertText', false, 'console.log("second");');
      await vi.waitFor(() =>
        expect(editor.querySelectorAll('pre code')[1]?.textContent).toContain(
          'console.log("second");'
        )
      );
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(updateMessageConnectMock).toHaveBeenCalledOnce());
      expect(updateMessageConnectMock).toHaveBeenCalledWith({
        roomId: expect.any(String),
        eventId: 'evt_edit',
        body: '```ts\nconst existing = true;\n```\n\n```js\nconsole.log("second");\n```'
      });
    });
  });

  describe('submit behavior', () => {
    it('inserts a raw timestamp token from the picker before sending', async () => {
      const { container } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeInEditor(editor, 'Call');
      await userEvent.click(q(container, 'button[aria-label="Insert timestamp"]')!);
      const dateInput = document.querySelector('input[type="date"]') as HTMLInputElement;
      const timezoneInput = document.querySelector(
        `input[list^="timestamp-timezones-"]`
      ) as HTMLInputElement;
      expect(dateInput).toBeTruthy();
      expect(timezoneInput).toBeTruthy();
      await vi.waitFor(() => expect(document.activeElement).toBe(dateInput));

      await changeInputValue(dateInput, '2025-04-27');
      await page.getByRole('combobox', { name: 'Hour' }).selectOptions('14');
      await page.getByRole('combobox', { name: 'Minute' }).selectOptions('30');
      await changeInputValue(timezoneInput, 'UTC');
      await userEvent.click(document.querySelector('button[type="submit"]')!);

      await vi.waitFor(() => expect(editor.textContent).toContain('<t:1745764200:F>'));
      await pressEditorKey(editor, 'Enter', { ctrlKey: true });

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalled());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        body: 'Call <t:1745764200:F>'
      });
    });

    it('uses Enter to complete an active mention before Ctrl+Enter can send', async () => {
      roomStateMock.members = [roomMember('alice')];
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeEditorLiteralText(editor, '@ali');
      await vi.waitFor(() =>
        expect(container.querySelector('[data-testid="mention-autocomplete"]')).toBeTruthy()
      );

      await pressEditorKey(editor, 'Enter');

      await vi.waitFor(() => expect(editor.textContent).toBe('@alice '));
      expect(mutationMock).not.toHaveBeenCalled();

      await pressEditorKey(editor, 'Enter', { ctrlKey: true });

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: '@alice'
      });
    });

    it('sends an underscore username after Visual mention completion', async () => {
      roomStateMock.members = [roomMember('chatto_bot')];
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeEditorLiteralText(editor, '@chatto');
      await vi.waitFor(() =>
        expect(container.querySelector('[data-testid="mention-autocomplete"]')).toBeTruthy()
      );
      await pressEditorKey(editor, 'Enter');
      await vi.waitFor(() => expect(editor.textContent).toBe('@chatto_bot '));
      await pressEditorKey(editor, 'Enter', { ctrlKey: true });

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: '@chatto_bot'
      });
    });

    it('sends literal backslashes typed in the Visual editor', async () => {
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeEditorLiteralText(editor, '\\o/ C:\\Users\\foo');
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: '\\o/ C:\\Users\\foo'
      });
    });

    it('sends plain text with Ctrl+Enter', async () => {
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeEditorLiteralText(editor, 'hello from shortcut');
      await pressEditorKey(editor, 'Enter', { ctrlKey: true });

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: 'hello from shortcut'
      });
    });

    it('lets bare Enter insert a line break on touch-primary devices', async () => {
      mockTouchPrimaryPointer();
      userPreferences.composerSendMode = 'enter';
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeEditorLiteralText(editor, 'first line');
      await pressEditorKey(editor, 'Enter');

      expect(mutationMock).not.toHaveBeenCalled();
      await vi.waitFor(() => expect(editor.querySelectorAll(':scope > p')).toHaveLength(2));

      await insertEditorLiteralText(editor, 'second line');
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: 'first line\n\nsecond line'
      });
    });

    it('inserts selected reply quotes without replacing draft text', async () => {
      let composerApi: MessageComposerApi | null = null;
      const { container } = await renderMessageComposer({
        roomId: 'room_456',
        onReady: (api) => {
          composerApi = api;
        }
      });
      const editor = await findEditor(container);

      await typeInEditor(editor, 'draft');
      await vi.waitFor(() => expect(composerApi).not.toBeNull());
      composerApi!.insertQuote('quoted text');

      await vi.waitFor(() => expect(editor.querySelector('blockquote')).toBeTruthy());
      expect(editor.textContent).toContain('draft');
      expect(editor.querySelector('blockquote')?.textContent).toBe('quoted text');
    });

    it('submits inserted selected reply quotes as blockquote markdown', async () => {
      let composerApi: MessageComposerApi | null = null;
      const { container, roomId } = await renderMessageComposer({
        roomId: 'room_456',
        onReady: (api) => {
          composerApi = api;
        }
      });
      const editor = await findEditor(container);

      await typeInEditor(editor, 'draft');
      await vi.waitFor(() => expect(composerApi).not.toBeNull());
      composerApi!.insertQuote('quoted text');
      await vi.waitFor(() => expect(editor.querySelector('blockquote')).toBeTruthy());

      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: 'draft\n\n> quoted text'
      });
    });

    it('preserves line breaks inside inserted reply quotes', async () => {
      let composerApi: MessageComposerApi | null = null;
      const { container } = await renderMessageComposer({
        roomId: 'room_456',
        onReady: (api) => {
          composerApi = api;
        }
      });
      const editor = await findEditor(container);

      await vi.waitFor(() => expect(composerApi).not.toBeNull());
      composerApi!.insertQuote('first line\nsecond line');

      await vi.waitFor(() => expect(editor.querySelector('blockquote')).toBeTruthy());
      expect(editor.querySelectorAll('blockquote p')).toHaveLength(2);
      expect(editor.querySelector('blockquote')?.textContent).toBe('first linesecond line');
    });

    it('renders structured selected reply quotes as nested blockquotes', async () => {
      let composerApi: MessageComposerApi | null = null;
      const { container } = await renderMessageComposer({
        roomId: 'room_456',
        onReady: (api) => {
          composerApi = api;
        }
      });
      const editor = await findEditor(container);

      await vi.waitFor(() => expect(composerApi).not.toBeNull());
      composerApi!.insertQuote([
        { quoteDepth: 0, text: 'a' },
        { quoteDepth: 1, text: 'nice, love it' },
        { quoteDepth: 0, text: ':D' }
      ]);

      await vi.waitFor(() => expect(editor.querySelector('blockquote blockquote')).toBeTruthy());
      const outerQuote = editor.querySelector('blockquote')!;
      const outerParagraphs = Array.from(outerQuote.children).filter(
        (child): child is HTMLParagraphElement => child instanceof HTMLParagraphElement
      );
      expect(outerParagraphs.map((paragraph) => paragraph.textContent)).toEqual(['a', ':D']);
      expect(editor.querySelector('blockquote blockquote p')?.textContent).toBe('nice, love it');
    });

    it('submits structured selected reply quotes as nested blockquote markdown', async () => {
      let composerApi: MessageComposerApi | null = null;
      const { container, roomId } = await renderMessageComposer({
        roomId: 'room_456',
        onReady: (api) => {
          composerApi = api;
        }
      });
      const editor = await findEditor(container);

      await typeInEditor(editor, 'draft');
      await vi.waitFor(() => expect(composerApi).not.toBeNull());
      composerApi!.insertQuote([{ quoteDepth: 1, text: 'quoted text' }]);
      await vi.waitFor(() => expect(editor.querySelector('blockquote blockquote')).toBeTruthy());

      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: 'draft\n\n> > quoted text'
      });
    });

    it('inserts a normal newline and sends with Ctrl+Enter', async () => {
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeEditorLiteralText(editor, 'hello from shortcut');
      await pressEditorKey(editor, 'Enter');
      expect(mutationMock).not.toHaveBeenCalled();
      await vi.waitFor(() => expect(editor.querySelectorAll(':scope > p')).toHaveLength(2));

      await pressEditorKey(editor, 'Enter', { ctrlKey: true });

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: 'hello from shortcut'
      });
    });

    it('uses Ctrl+Enter for a structural paragraph break when Return sends', async () => {
      userPreferences.composerSendMode = 'enter';
      const { container, roomId } = await renderMessageComposer({ roomId: 'room-enter-send' });
      const editor = await findEditor(container);

      await typeEditorLiteralText(editor, 'first');
      await pressEditorKey(editor, 'Enter', { ctrlKey: true });
      expect(mutationMock).not.toHaveBeenCalled();
      await vi.waitFor(() => expect(editor.querySelectorAll(':scope > p')).toHaveLength(2));
      await insertEditorLiteralText(editor, 'second');

      await pressEditorKey(editor, 'Enter');
      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: 'first\n\nsecond'
      });
    });

    it('keeps Shift+Enter as a visual hard break when Return sends', async () => {
      userPreferences.composerSendMode = 'enter';
      const { container } = await renderMessageComposer({ roomId: 'room-hard-break' });
      const editor = await findEditor(container);

      await typeEditorLiteralText(editor, 'first');
      await pressEditorKey(editor, 'Enter', { shiftKey: true });
      await insertEditorLiteralText(editor, 'second');

      expect(mutationMock).not.toHaveBeenCalled();
      expect(editor.querySelectorAll(':scope > p')).toHaveLength(1);
      expect(editor.querySelector('p > br')).toBeTruthy();
    });

    it('does not send while an input method is composing text', async () => {
      userPreferences.composerSendMode = 'enter';
      const { container } = await renderMessageComposer({ roomId: 'room-composing-enter' });
      const editor = await findEditor(container);

      await typeEditorLiteralText(editor, 'composing');
      await pressEditorKey(editor, 'Enter', { isComposing: true });

      expect(mutationMock).not.toHaveBeenCalled();
    });

    it('posts markdown after TipTap formatting shortcuts are applied', async () => {
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeEditorKeys(editor, '**bold**');
      await vi.waitFor(() => expect(editor.querySelector('strong')?.textContent).toBe('bold'));
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: '**bold**'
      });
    });

    it.each([
      { label: 'Bold', tag: 'strong', text: 'bold', markdown: '**bold**' },
      { label: 'Underline', tag: 'u', text: 'underlined', markdown: '__underlined__' },
      { label: 'Strikethrough', tag: 's', text: 'deleted', markdown: '~~deleted~~' }
    ])(
      'posts markdown after the $label composer formatting button is applied',
      async ({ label, tag, text, markdown }) => {
        const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
        const editor = await findEditor(container);
        await openFormattingShelf(container);
        const boldButton = q(container, `button[aria-label="${label}"]`) as HTMLButtonElement;

        await userEvent.click(boldButton);
        await expect.element(boldButton).toHaveAttribute('aria-pressed', 'true');
        await insertEditorLiteralText(editor, text);
        await vi.waitFor(() => expect(editor.querySelector(tag)?.textContent).toBe(text));
        (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

        await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
        expect(mutationMock.mock.calls[0][1].input).toMatchObject({
          roomId,
          body: markdown
        });
      }
    );

    it('clears inline code formatting after an inline-code-only draft is deleted', async () => {
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeEditorKeys(editor, '`code`');
      await vi.waitFor(() => expect(editor.querySelector('p code')?.textContent).toBe('code'));

      // Let the editor process the selection before the browser deletes it.
      await selectEditorContents(editor);
      document.execCommand('delete');
      await tick();
      await vi.waitFor(() => expect(editor.textContent).toBe(''));

      await insertEditorLiteralText(editor, 'plain');
      await vi.waitFor(() => {
        expect(editor.textContent).toBe('plain');
        expect(editor.querySelector('p code')).toBeNull();
      });

      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: 'plain'
      });
    });

    it('posts markdown after typed markdown link syntax is applied', async () => {
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeEditorLiteralText(editor, '[example](https://example.com)');
      await vi.waitFor(() => {
        const link = editor.querySelector('a');
        expect(link?.textContent).toBe('example');
        expect(link?.getAttribute('href')).toBe('https://example.com');
      });
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: '[example](https://example.com)'
      });
    });

    it('round-trips a pasted labelled Markdown channel link', async () => {
      const body = '[#announcements](https://chat.chatto.run/chat/-/REEi0LIuxqwQl3F)';
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      editor.focus();
      pasteText(editor, body);

      await vi.waitFor(() => {
        const link = editor.querySelector('a');
        expect(link?.textContent).toBe('#announcements');
        expect(link?.getAttribute('href')).toBe('https://chat.chatto.run/chat/-/REEi0LIuxqwQl3F');
      });
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({ roomId, body });
    });

    it('round-trips a pasted Markdown channel link surrounded by prose', async () => {
      const url = 'https://chat.chatto.run/chat/-/REEi0LIuxqwQl3F';
      const body = `See [#announcements](${url}) for details`;
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      editor.focus();
      pasteText(editor, body);

      await vi.waitFor(() => {
        expect(editor.textContent).toBe('See #announcements for details');
        const link = editor.querySelector('a');
        expect(link?.textContent).toBe('#announcements');
        expect(link?.getAttribute('href')).toBe(url);
      });
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({ roomId, body });
    });

    it('uses the Markdown link from plain text when pasted HTML is also available', async () => {
      const url = 'https://chat.chatto.run/chat/-/REEi0LIuxqwQl3F';
      const body = `[#announcements](${url})`;
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      editor.focus();
      pasteText(editor, body, `<a href="https://wrong.example/">wrong label</a>`);

      await vi.waitFor(() => {
        const link = editor.querySelector('a');
        expect(link?.textContent).toBe('#announcements');
        expect(link?.getAttribute('href')).toBe(url);
      });
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({ roomId, body });
    });

    it('preserves a single pasted line break without creating separate paragraphs', async () => {
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      editor.focus();
      pasteText(editor, 'test line one\ntest line two');

      await vi.waitFor(() => {
        expect(editor.querySelectorAll(':scope > p')).toHaveLength(1);
        expect(editor.querySelectorAll('br')).toHaveLength(1);
      });

      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: 'test line one  \ntest line two'
      });
    });

    it('submits pasted GFM table syntax in a renderable form', async () => {
      const body = '| Name | Role |\n| --- | --- |\n| Ada | Admin |';
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      editor.focus();
      pasteText(editor, body);

      await vi.waitFor(() => expect(editor.querySelectorAll('br')).toHaveLength(2));
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      const submittedBody = mutationMock.mock.calls[0][1].input.body as string;
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({ roomId });
      expect(await renderMarkdown(submittedBody)).toContain('<table>');
    });

    it('converts pasted blockquote Markdown and posts it as a rendered quote', async () => {
      const body = '> moo';
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      editor.focus();
      pasteText(editor, body);

      await vi.waitFor(() => {
        expect(editor.querySelector('blockquote')?.textContent).toBe('moo');
      });
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({ roomId, body });
    });

    it('preserves active inline formatting when pasting plain text', async () => {
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      editor.focus();
      await pressEditorKey(
        editor,
        'b',
        navigator.platform.startsWith('Mac') ? { metaKey: true } : { ctrlKey: true }
      );
      pasteText(editor, 'pasted text');

      await vi.waitFor(() => {
        expect(editor.querySelector('strong')?.textContent).toBe('pasted text');
      });
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: '**pasted text**'
      });
    });

    it('combines active inline formatting with a pasted autolink', async () => {
      const url = 'https://example.com/';
      const { container } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      editor.focus();
      await pressEditorKey(
        editor,
        'b',
        navigator.platform.startsWith('Mac') ? { metaKey: true } : { ctrlKey: true }
      );
      pasteText(editor, url);

      await vi.waitFor(() => {
        expect(editor.querySelector('.composer-pill-preview')).toBeNull();
        expect(editor.querySelector('a:not(.url-link)')?.textContent).toBe(url);
        expect(editor.querySelector('strong')?.textContent).toBe(url);
      });
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();
      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input.body).toBe(`**${url}**`);
    });

    it('pastes unsupported Markdown syntax literally over selected text', async () => {
      const { container } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeInEditor(editor, 'replace me');
      await selectEditorContents(editor);
      pasteText(editor, '---');

      await vi.waitFor(() => {
        expect(editor.textContent).toBe('---');
        expect(editor.querySelector('hr')).toBeNull();
      });
    });

    it('preserves an intentional blank line in pasted text', async () => {
      const body = 'first paragraph\n\nsecond paragraph';
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      editor.focus();
      pasteText(editor, body);

      await vi.waitFor(() => expect(editor.querySelectorAll(':scope > p')).toHaveLength(2));
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({ roomId, body });
    });

    it('preserves pasted fenced code without adding line breaks between source lines', async () => {
      const body = [
        '```go',
        'type Conn struct {',
        '\trwc     io.ReadWriteCloser',
        '\terr     error',
        '\tr, w, x sync.Mutex',
        '}',
        '```'
      ].join('\n');
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      editor.focus();
      pasteText(editor, body);

      await vi.waitFor(() => {
        expect(editor.querySelector('pre code')?.textContent).toBe(
          'type Conn struct {\n\trwc     io.ReadWriteCloser\n\terr     error\n\tr, w, x sync.Mutex\n}'
        );
      });
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({ roomId, body });
    });

    it('prefers plain text when pasted clipboard data also contains HTML', async () => {
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      editor.focus();
      pasteText(editor, 'plain line one\nplain line two', '<p>wrong HTML</p><p>content</p>');

      await vi.waitFor(() => {
        expect(editor.textContent).toBe('plain line oneplain line two');
        expect(editor.querySelectorAll(':scope > p')).toHaveLength(1);
      });
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: 'plain line one  \nplain line two'
      });
    });

    it('preserves multiline text pasted while editing', async () => {
      roomStateMock.editState.eventId = 'evt_edit';
      roomStateMock.editState.originalBody = 'original body';
      const { container } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await vi.waitFor(() => expect(editor.textContent).toBe('original body'));
      await placeCaretAtEditorEnd(editor);
      pasteText(editor, 'edited line one\nedited line two');

      await vi.waitFor(() => expect(editor.querySelectorAll('br')).toHaveLength(1));
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(updateMessageConnectMock).toHaveBeenCalledOnce());
      expect(updateMessageConnectMock).toHaveBeenCalledWith({
        roomId: expect.any(String),
        eventId: 'evt_edit',
        body: 'original bodyedited line one  \nedited line two'
      });
    });

    it('pastes multiline text literally inside an active code block', async () => {
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeEditorLiteralText(editor, '```go ');
      await vi.waitFor(() => expect(editor.querySelector('pre code')).toBeTruthy());
      pasteText(editor, 'line one\nline two');

      await vi.waitFor(() => {
        expect(editor.querySelector('pre code')?.textContent).toBe('line one\nline two');
      });
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: '```go\nline one\nline two\n```'
      });
    });

    it('keeps typed space after a pasted autolink outside the link', async () => {
      const url = 'https://www.spiegel.de/';
      const { container } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      editor.focus();
      pasteText(editor, url);
      await vi.waitFor(() => {
        const link = editor.querySelector('a:not(.url-link)');
        expect(link?.textContent).toBe(url);
        expect(link?.getAttribute('href')).toBe(url);
      });

      await insertEditorLiteralText(editor, ' after');

      await vi.waitFor(() => {
        const links = editor.querySelectorAll('a:not(.url-link)');
        expect(links).toHaveLength(1);
        expect(links[0]?.textContent).toBe(url);
      });
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();
      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input.body).toBe(`${url} after`);
    });

    it('posts fresh literal HTML-looking text without entity corruption', async () => {
      const body = '<script>alert(1)</script> & <b>bold?</b> &lt;x&gt;';
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeInEditor(editor, body);
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body
      });
    });

    it('posts fresh plain less-than text without entity corruption', async () => {
      const body = 'x < 5';
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeInEditor(editor, body);
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body
      });
    });

    it('posts fresh plain greater-than text without entity corruption', async () => {
      const body = 'x > 5';
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeInEditor(editor, body);
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body
      });
    });

    it('escapes fresh leading blockquote markers typed as literal text', async () => {
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeInEditor(editor, '> not a quote');
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: '&gt; not a quote'
      });
    });

    it('edits the active markdown link href from the composer controls', async () => {
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeEditorLiteralText(editor, '[example](https://example.com)');
      await vi.waitFor(() => expect(editor.querySelector('a')?.textContent).toBe('example'));

      const hrefInput = q(container, 'input[aria-label="Link URL"]') as HTMLInputElement;
      await expect.element(hrefInput).toHaveValue('https://example.com');
      await changeInputValue(hrefInput, 'https://chatto.test/docs');

      await vi.waitFor(() =>
        expect(editor.querySelector('a')?.getAttribute('href')).toBe('https://chatto.test/docs')
      );
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: '[example](https://chatto.test/docs)'
      });
    });

    it('removes the active markdown link from the composer controls', async () => {
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeEditorLiteralText(editor, '[example](https://example.com)');
      await vi.waitFor(() => expect(editor.querySelector('a')?.textContent).toBe('example'));

      (q(container, 'button[title="Remove link"]') as HTMLButtonElement).click();
      await vi.waitFor(() => expect(editor.querySelector('a')).toBeNull());
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: 'example'
      });
    });

    it('posts fenced markdown after typed code fence syntax is applied', async () => {
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeEditorLiteralText(editor, '```ts ');
      await vi.waitFor(() => expect(editor.querySelector('pre code')).toBeTruthy());

      document.execCommand('insertText', false, 'const answer = 42;');
      await vi.waitFor(() =>
        expect(editor.querySelector('pre code')?.textContent).toContain('const answer = 42;')
      );
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: '```ts\nconst answer = 42;\n```'
      });
    });

    it('converts a code fence on the current visual line after normal text', async () => {
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeEditorLiteralText(editor, 'or this:');
      await pressEditorKey(editor, 'Enter');
      await insertEditorLiteralText(editor, '```go ');

      await vi.waitFor(() => expect(editor.querySelector('pre code')).toBeTruthy());
      document.execCommand('insertText', false, 'IO.puts("moo")');
      await vi.waitFor(() =>
        expect(editor.querySelector('pre code')?.textContent).toContain('IO.puts("moo")')
      );

      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: 'or this:\n\n```go\nIO.puts("moo")\n```'
      });
    });

    it('converts a second code fence after an existing code block and normal text', async () => {
      roomStateMock.editState.eventId = 'evt_edit';
      roomStateMock.editState.originalBody = '```text\nmoo\nquack\n```';
      const { container } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await vi.waitFor(() => expect(editor.querySelectorAll('pre code')).toHaveLength(1));
      await placeCaretAtEditorEnd(editor);
      await insertEditorLiteralText(editor, 'or this:');
      await pressEditorKey(editor, 'Enter');
      await insertEditorLiteralText(editor, '```go ');
      await vi.waitFor(() => expect(editor.querySelectorAll('pre code')).toHaveLength(2));

      document.execCommand('insertText', false, 'IO.puts("moo")');
      await vi.waitFor(() =>
        expect(editor.querySelectorAll('pre code')[1]?.textContent).toContain('IO.puts("moo")')
      );
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(updateMessageConnectMock).toHaveBeenCalledOnce());
      expect(updateMessageConnectMock).toHaveBeenCalledWith({
        roomId: expect.any(String),
        eventId: 'evt_edit',
        body: '```text\nmoo\nquack\n```\n\nor this:\n\n```go\nIO.puts("moo")\n```'
      });
    });

    it('uses native Enter for a structural newline inside an active code block', async () => {
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeEditorLiteralText(editor, '```ts ');
      await vi.waitFor(() => expect(editor.querySelector('pre code')).toBeTruthy());

      document.execCommand('insertText', false, 'const first = 1;');
      await vi.waitFor(() =>
        expect(editor.querySelector('pre code')?.textContent).toContain('const first = 1;')
      );
      await pressEditorKey(editor, 'Enter');
      document.execCommand('insertText', false, 'const second = 2;');

      await vi.waitFor(() =>
        expect(editor.querySelector('pre code')?.textContent).toContain(
          'const first = 1;\nconst second = 2;'
        )
      );
      expect(editor.querySelectorAll('pre code')).toHaveLength(1);

      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: '```ts\nconst first = 1;\nconst second = 2;\n```'
      });
    });

    it('lets native Enter insert a structural paragraph break without submitting', async () => {
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeEditorLiteralText(editor, 'first');
      await pressEditorKey(editor, 'Enter');
      expect(mutationMock).not.toHaveBeenCalled();
      document.execCommand('insertText', false, 'second');
      await vi.waitFor(() => expect(editor.querySelectorAll(':scope > p')).toHaveLength(2));

      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: 'first\n\nsecond'
      });
    });

    it('sends with Cmd+Enter inside an active code block', async () => {
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeEditorLiteralText(editor, '```ts ');
      await vi.waitFor(() => expect(editor.querySelector('pre code')).toBeTruthy());
      document.execCommand('insertText', false, 'const answer = 42;');
      await vi.waitFor(() =>
        expect(editor.querySelector('pre code')?.textContent).toContain('const answer = 42;')
      );

      await pressEditorKey(editor, 'Enter', { metaKey: true });

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: '```ts\nconst answer = 42;\n```'
      });
    });

    it('keeps leading plus signs when typing and sending visual lines', async () => {
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);
      await typeEditorLiteralText(editor, '+ first');
      await pressEditorKey(editor, 'Enter');
      await insertEditorLiteralText(editor, '+ second');
      expect(editor.querySelector('ul')).toBeNull();
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();
      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: '+ first\n\n+ second'
      });
    });

    it.each(['-', '*'])(
      'lets native Enter continue a %s bullet list instead of submitting',
      async (marker) => {
        const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
        const editor = await findEditor(container);

        await typeEditorLiteralText(editor, marker + ' first');
        await vi.waitFor(() => expect(editor.querySelector('ul li')?.textContent).toBe('first'));
        await pressEditorKey(editor, 'Enter');
        expect(mutationMock).not.toHaveBeenCalled();

        document.execCommand('insertText', false, 'second');
        await vi.waitFor(() => expect(editor.querySelectorAll('ul li')).toHaveLength(2));
        await vi.waitFor(() =>
          expect(editor.querySelectorAll('ul li')[1]?.textContent).toBe('second')
        );

        (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

        await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
        expect(mutationMock.mock.calls[0][1].input).toMatchObject({
          roomId,
          body: '- first\n- second'
        });
      }
    );

    it('indents visual list items with both the toolbar and Tab', async () => {
      const { container } = await renderMessageComposer({ roomId: 'visual-list-indent' });
      const editor = await findEditor(container);
      await openFormattingShelf(container);
      const indent = q(container, 'button[aria-label="Indent"]') as HTMLButtonElement;
      const outdent = q(container, 'button[aria-label="Outdent"]') as HTMLButtonElement;

      await typeEditorLiteralText(editor, '- first');
      await pressEditorKey(editor, 'Enter');
      document.execCommand('insertText', false, 'second');
      await vi.waitFor(() => expect(indent.disabled).toBe(false));

      // One real click covers the pointer path. Each real click waits for several
      // frames, which are slow when the full suite runs in parallel.
      await userEvent.click(indent);
      await vi.waitFor(() => expect(editor.querySelectorAll('ul ul li')).toHaveLength(1));
      await pressEditorKey(editor, 'Tab', { shiftKey: true });
      await vi.waitFor(() => expect(editor.querySelectorAll(':scope > ul > li')).toHaveLength(2));

      await pressEditorKey(editor, 'Tab');
      await vi.waitFor(() => expect(editor.querySelectorAll('ul ul li')).toHaveLength(1));
      outdent.click();
      await vi.waitFor(() => expect(editor.querySelectorAll(':scope > ul > li')).toHaveLength(2));
    });

    it('sends with Ctrl+Enter from the visible trailing paragraph after leaving a bullet list', async () => {
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeEditorLiteralText(editor, '- first');
      await vi.waitFor(() => expect(editor.querySelector('ul li')?.textContent).toBe('first'));
      await pressEditorKey(editor, 'Enter');
      await vi.waitFor(() => expect(editor.querySelectorAll('ul li')).toHaveLength(2));
      await pressEditorKey(editor, 'Enter');
      expect(mutationMock).not.toHaveBeenCalled();
      await vi.waitFor(() => expect(editor.querySelectorAll('ul li')).toHaveLength(1));

      await pressEditorKey(editor, 'Enter', { ctrlKey: true });

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: '- first'
      });
    });

    it('sends with Cmd+Enter inside a bullet list', async () => {
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeEditorLiteralText(editor, '- first');
      await vi.waitFor(() => expect(editor.querySelector('ul li')?.textContent).toBe('first'));
      await pressEditorKey(editor, 'Enter', { metaKey: true });

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: '- first'
      });
    });

    it('starts a bullet list from a visual line after structural breaks', async () => {
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeEditorLiteralText(editor, 'Things I hate:');
      await pressEditorKey(editor, 'Enter');
      await pressEditorKey(editor, 'Enter');
      await insertEditorLiteralText(editor, '- ');
      await vi.waitFor(() => expect(editor.querySelector('ul li')).toBeTruthy());
      expect(editor.querySelectorAll(':scope > p')).toHaveLength(2);

      document.execCommand('insertText', false, 'lists');
      await vi.waitFor(() => expect(editor.querySelector('ul li')?.textContent).toBe('lists'));

      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: 'Things I hate:\n\n- lists'
      });
    });

    it('starts an ordered list from a visual line after a structural break', async () => {
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeEditorLiteralText(editor, 'Things I like:');
      await pressEditorKey(editor, 'Enter');
      await insertEditorLiteralText(editor, '1. ');
      await vi.waitFor(() => expect(editor.querySelector('ol li')).toBeTruthy());

      document.execCommand('insertText', false, 'lists');
      await vi.waitFor(() => expect(editor.querySelector('ol li')?.textContent).toBe('lists'));

      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: 'Things I like:\n\n1. lists'
      });
    });

    it('lets native Enter leave a heading without submitting', async () => {
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeEditorLiteralText(editor, '# Heading');
      await vi.waitFor(() => expect(editor.querySelector('h1')?.textContent).toBe('Heading'));
      expect(Array.from(editor.children).map((child) => child.tagName)).toEqual(['H1']);
      await pressEditorKey(editor, 'Enter');
      expect(mutationMock).not.toHaveBeenCalled();

      document.execCommand('insertText', false, 'body');
      await vi.waitFor(() => expect(editor.querySelector('p')?.textContent).toBe('body'));
      expect(getComputedStyle(editor.querySelector('p')!).marginTop).not.toBe('0px');
      await pressEditorKey(editor, 'Enter');
      expect(mutationMock).not.toHaveBeenCalled();

      await pressEditorKey(editor, 'Enter', { ctrlKey: true });

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: '# Heading\n\nbody'
      });
    });

    it('preserves literal trailing hashes in heading text when sending', async () => {
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeEditorLiteralText(editor, '# test #');
      await vi.waitFor(() => expect(editor.querySelector('h1')?.textContent).toBe('test #'));
      expect(Array.from(editor.children).map((child) => child.tagName)).toEqual(['H1']);

      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: '# test &#35;'
      });
    });

    it('preserves multiple literal trailing hashes in heading text when sending', async () => {
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeEditorLiteralText(editor, '# test ##');
      await vi.waitFor(() => expect(editor.querySelector('h1')?.textContent).toBe('test ##'));
      expect(Array.from(editor.children).map((child) => child.tagName)).toEqual(['H1']);

      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: '# test &#35;&#35;'
      });
    });

    it('updates the active code block language from the composer controls', async () => {
      const { container, roomId } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeEditorLiteralText(editor, '```ts ');
      await vi.waitFor(() => expect(editor.querySelector('pre code')).toBeTruthy());
      await vi.waitFor(() =>
        expect(editor.querySelector('pre')).toHaveAttribute('data-language', 'ts')
      );
      document.execCommand('insertText', false, 'const answer = 42;');

      const languageSelect = q(
        container,
        'select[aria-label="Code language"]'
      ) as HTMLSelectElement;
      await expect.element(languageSelect).toHaveValue('ts');
      await changeSelectValue(languageSelect, 'js');

      await vi.waitFor(() =>
        expect(editor.querySelector('code')?.classList.contains('language-js')).toBe(true)
      );
      await vi.waitFor(() =>
        expect(editor.querySelector('pre')).toHaveAttribute('data-language', 'js')
      );
      expect(editor.querySelector('pre code span')).toBeTruthy();
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: '```js\nconst answer = 42;\n```'
      });
    });

    it('posts normalized body and all thread/reply options', async () => {
      const onMessageSent = vi.fn();
      roomStateMock.replyState!.startReply('evt_reply_to', 'Reply target', 'excerpt');
      const { container, roomId } = await renderMessageComposer({
        roomId: 'room_456',
        inThread: 'evt_thread_root',
        showAlsoSendToChannel: true,
        onMessageSent
      });
      const editor = await findEditor(container, 'thread-reply-input');

      await typeInEditor(editor, 'hello world');
      const echoToggle = q(
        container,
        'button[aria-label="Echo: Also send to channel"]'
      ) as HTMLButtonElement;
      expect(echoToggle.closest('[data-testid="composer-action-toolbar"]')).toBeTruthy();
      expect(echoToggle).toMatchTextContent('Echo');
      expect(echoToggle.querySelector('.iconify')).toHaveClass('icon-[uil--megaphone]');
      expect(echoToggle.querySelector('span:not(.iconify)')).toHaveClass(
        'hidden',
        '@min-[560px]/composer:inline'
      );
      expect(echoToggle).not.toHaveClass('active:scale-[0.96]');
      echoToggle.click();
      await expectAccentColour(echoToggle);
      const sendButton = q(
        container,
        'button[aria-label="Send: Send message"]'
      ) as HTMLButtonElement;
      expect(sendButton).toMatchTextContent('Send');
      expect(sendButton.querySelector('span:not(.iconify)')).toHaveClass(
        'hidden',
        '@min-[560px]/composer:inline'
      );
      sendButton.click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: 'hello world',
        attachments: null,
        threadRootEventId: 'evt_thread_root',
        inReplyTo: 'evt_reply_to',
        alsoSendToChannel: true
      });
      await vi.waitFor(() => expect(roomStateMock.replyState!.messageEventId).toBeNull());
      expect(onMessageSent).toHaveBeenCalledWith(
        expect.objectContaining({
          id: 'msg_123',
          event: expect.objectContaining({ kind: TimelineEventKind.MessagePosted })
        })
      );
      expect(roomUnread.setRoomUnread).toHaveBeenCalledWith(roomId, false);
      const { requestScrollToBottom } = roomStateMock.scrollState;
      expect(requestScrollToBottom).toHaveBeenCalledOnce();
      // The scroll request can clear a historical window, so the event must follow it.
      expect(requestScrollToBottom.mock.invocationCallOrder[0]).toBeLessThan(
        onMessageSent.mock.invocationCallOrder[0]
      );
    });

    it('sends a new thread root through the normal message success callback', async () => {
      const onMessageSent = vi.fn();
      const { container, roomId } = await renderMessageComposer({
        roomId: 'room_456',
        showCreateThread: true,
        onMessageSent
      });
      const editor = await findEditor(container);
      const threadToggle = q(
        container,
        'button[aria-label="Thread: Post as thread"]'
      ) as HTMLButtonElement;

      await expect.element(threadToggle).toHaveAttribute('aria-pressed', 'false');
      expect(threadToggle.closest('[data-testid="composer-action-toolbar"]')).toBeTruthy();
      expect(threadToggle).toMatchTextContent('Thread');
      expect(threadToggle.querySelector('span:not(.iconify)')).toHaveClass(
        'hidden',
        '@min-[560px]/composer:inline'
      );
      expect(threadToggle).not.toHaveClass('active:scale-[0.96]');
      await typeInEditor(editor, 'discuss this');
      await userEvent.click(threadToggle);
      await expectAccentColour(threadToggle);
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId,
        body: 'discuss this',
        createThread: true
      });
      await vi.waitFor(() => expect(onMessageSent).toHaveBeenCalledOnce());
      expect(onMessageSent).toHaveBeenCalledWith(expect.objectContaining({ id: 'msg_123' }));
      await expect.element(threadToggle).toHaveAttribute('aria-pressed', 'false');
    });

    it('defaults Thread on for Encouraged drafts while preserving an explicit opt-out', async () => {
      const rendered = await renderMessageComposer({
        roomId: 'room_456',
        showCreateThread: true,
        createThreadDefault: true,
        threadsEncouraged: true
      });
      const threadToggle = q(
        rendered.container,
        'button[aria-label="Thread: Post as thread"]'
      ) as HTMLButtonElement;

      await expect.element(threadToggle).toHaveAttribute('aria-pressed', 'true');
      await userEvent.click(threadToggle);
      await expect.element(threadToggle).toHaveAttribute('aria-pressed', 'false');

      await rendered.rerender({ threadsEncouraged: true });
      await expect.element(threadToggle).toHaveAttribute('aria-pressed', 'false');

      const editor = await findEditor(rendered.container);
      await typeInEditor(editor, 'flat by choice');
      await userEvent.click(
        q(rendered.container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement
      );
      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({ createThread: false });
      await expect.element(threadToggle).toHaveAttribute('aria-pressed', 'true');
    });

    const latestThread = (expiresAt = Date.now() + 60_000) => ({
      threadRootEventId: 'previous-root',
      expiresAt
    });
    const sendButton = (container: HTMLElement) =>
      q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement;

    it('suggests the latest thread while the user writes and still posts to the room', async () => {
      const onMessageSent = vi.fn();
      const { container, getByTestId } = await renderMessageComposer({
        roomId: 'room_456',
        showCreateThread: true,
        createThreadDefault: true,
        getLatestThreadRootCandidate: () => latestThread(),
        onMessageSent
      });
      const hint = getByTestId('latest-thread-hint');
      await expect.element(hint).not.toBeInTheDocument();

      const editor = await findEditor(container);
      await typeInEditor(editor, 'a distinct topic');
      await expect.element(hint).toMatchTextContent('The latest message has a thread.');
      await expect.element(hint.getByRole('button', { name: 'Reply there' })).toBeVisible();

      await userEvent.click(sendButton(container));
      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        body: 'a distinct topic',
        threadRootEventId: null,
        createThread: true
      });
      expect(onMessageSent).toHaveBeenCalledOnce();
    });

    it('moves the draft into the latest thread and opens it', async () => {
      sessionStorage.setItem('chatto:draft:room_456:thread:previous-root', 'earlier thread draft');
      const onOpenLatestThread = vi.fn();
      const { container, getByRole, getByTestId } = await renderMessageComposer(
        {
          roomId: 'room_456',
          getLatestThreadRootCandidate: () => latestThread(),
          onOpenLatestThread
        },
        { exactRoomId: true }
      );
      const editor = await findEditor(container);
      await typeInEditor(editor, 'continue this thought');
      await userEvent.click(getByRole('button', { name: 'Reply there' }));

      expect(onOpenLatestThread).toHaveBeenCalledExactlyOnceWith('previous-root');
      expect(sessionStorage.getItem('chatto:draft:room_456:thread:previous-root')).toBe(
        'earlier thread draft\n\ncontinue this thought'
      );
      expect(sessionStorage.getItem('chatto:draft:room_456')).toBeNull();
      await expect.element(editor).toHaveTextContent('');
      await expect.element(getByTestId('latest-thread-hint')).not.toBeInTheDocument();
      expect(mutationMock).not.toHaveBeenCalled();
    });

    it('hides the suggestion when it expires', async () => {
      const { container, getByTestId } = await renderMessageComposer({
        roomId: 'room_456',
        getLatestThreadRootCandidate: () => latestThread(Date.now() + 300)
      });
      const editor = await findEditor(container);
      await typeInEditor(editor, 'a new topic after a break');
      const hint = getByTestId('latest-thread-hint');
      await expect.element(hint).toBeInTheDocument();
      await expect.element(hint).not.toBeInTheDocument();
    });

    it('does not suggest the latest thread for an expired candidate', async () => {
      const { container, getByTestId } = await renderMessageComposer({
        roomId: 'room_456',
        getLatestThreadRootCandidate: () => latestThread(Date.now() - 1)
      });
      const editor = await findEditor(container);
      await typeInEditor(editor, 'a new topic after a break');
      await expect.element(sendButton(container)).toBeEnabled();
      await expect.element(getByTestId('latest-thread-hint')).not.toBeInTheDocument();
    });

    it('notes under a room reply that the room encourages threads', async () => {
      const rendered = await renderMessageComposer({ roomId: 'room_456', threadsEncouraged: true });
      const hint = rendered.getByTestId('threads-encouraged-hint');
      await expect.element(hint).not.toBeInTheDocument();

      roomStateMock.replyState!.startReply('previous-root', 'Reply target', 'excerpt');
      await expect.element(hint).toMatchTextContent('Threads are encouraged in this room.');

      await rendered.rerender({ threadsEncouraged: false });
      await expect.element(hint).not.toBeInTheDocument();
    });

    it('does not suggest the latest thread for an explicit room reply', async () => {
      roomStateMock.replyState!.startReply('previous-root', 'Reply target', 'excerpt');
      const { container, getByTestId } = await renderMessageComposer({
        roomId: 'room_456',
        getLatestThreadRootCandidate: () => latestThread()
      });
      const editor = await findEditor(container);
      await typeInEditor(editor, 'reply to the selected message');
      await expect.element(getByTestId('latest-thread-hint')).not.toBeInTheDocument();
      await userEvent.click(sendButton(container));
      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        threadRootEventId: null,
        inReplyTo: 'previous-root'
      });
    });

    it('does not suggest another thread inside a thread', async () => {
      const getLatestThreadRootCandidate = vi.fn(() => latestThread());
      const { container, getByTestId } = await renderMessageComposer({
        roomId: 'room_456',
        inThread: 'current-thread',
        getLatestThreadRootCandidate
      });
      const editor = await findEditor(container, 'thread-reply-input');
      await typeInEditor(editor, 'stay in this thread');
      await expect.element(getByTestId('latest-thread-hint')).not.toBeInTheDocument();
      expect(getLatestThreadRootCandidate).not.toHaveBeenCalled();
      await userEvent.click(sendButton(container));
      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input.threadRootEventId).toBe('current-thread');
    });

    it('keeps Required thread creation visible, locked on, and reactive to policy changes', async () => {
      const onMessageSent = vi.fn();
      const rendered = await renderMessageComposer({
        roomId: 'room_456',
        showCreateThread: true,
        createThreadRequired: false,
        onMessageSent
      });
      const editor = await findEditor(rendered.container);
      const threadToggle = q(
        rendered.container,
        'button[aria-label="Thread: Post as thread"]'
      ) as HTMLButtonElement;

      await expect.element(threadToggle).toHaveAttribute('aria-pressed', 'false');
      expect(threadToggle.disabled).toBe(false);

      await rendered.rerender({ createThreadRequired: true });
      await expect.element(threadToggle).toHaveAttribute('aria-pressed', 'true');
      expect(threadToggle.disabled).toBe(true);

      await typeInEditor(editor, 'required thread root');
      (
        q(rendered.container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement
      ).click();
      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId: rendered.roomId,
        body: 'required thread root',
        createThread: true
      });
      await vi.waitFor(() => expect(onMessageSent).toHaveBeenCalledOnce());

      await rendered.rerender({ createThreadRequired: false });
      await expect.element(threadToggle).toHaveAttribute('aria-pressed', 'false');
      expect(threadToggle.disabled).toBe(false);
    });

    it('clears hidden thread creation state when navigating to another room', async () => {
      const rendered = await renderMessageComposer(
        { roomId: 'channel-room', showCreateThread: true },
        { exactRoomId: true }
      );
      const editor = await findEditor(rendered.container);
      const threadToggle = q(
        rendered.container,
        'button[aria-label="Thread: Post as thread"]'
      ) as HTMLButtonElement;

      threadToggle.click();
      await rendered.rerender({ roomId: 'dm-room', showCreateThread: false });
      expect(q(rendered.container, 'button[aria-label="Thread: Post as thread"]')).toBeNull();

      await typeInEditor(editor, 'hello from the DM');
      (
        q(rendered.container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement
      ).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        roomId: 'dm-room',
        body: 'hello from the DM',
        createThread: false
      });
    });

    it('asks for confirmation before sending a virtual role mention', async () => {
      mutationMock.mockResolvedValueOnce({ data: mutationData, error: null });

      const { container, getByRole, getByText } = await renderMessageComposer({
        roomId: 'room_456'
      });
      const editor = await findEditor(container);

      await typeInEditor(editor, '@all hello');
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await expect.element(getByRole('dialog', { name: 'Send mention' })).toBeInTheDocument();
      await expect
        .element(getByText('This message contains a mention that may notify multiple people.'))
        .toBeInTheDocument();
      expect(mutationMock).not.toHaveBeenCalled();

      await userEvent.click(getByRole('button', { name: 'Send anyway' }));

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input).toMatchObject({
        body: '@all hello',
        attachments: null
      });
      expect(mutationMock.mock.calls[0][1].input).not.toHaveProperty('mentionConfirmationToken');
    });

    it('asks for confirmation before sending a known role mention', async () => {
      listRolesConnectMock.mockResolvedValueOnce({
        roles: [{ name: 'mods', isSystem: false, position: 10, pingable: false }]
      });

      const { container, getByRole } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await vi.waitFor(() => expect(listRolesConnectMock).toHaveBeenCalledOnce());
      await tick();
      await typeInEditor(editor, '@mods hello');
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await expect.element(getByRole('dialog', { name: 'Send mention' })).toBeInTheDocument();
      expect(mutationMock).not.toHaveBeenCalled();
    });

    it('waits for the role catalog before deciding whether a role mention needs confirmation', async () => {
      const roleLoad = deferred<{
        roles: { name: string; isSystem: boolean; position: number; pingable: boolean }[];
      }>();
      listRolesConnectMock.mockReturnValueOnce(roleLoad.promise);

      const { container, getByRole } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeInEditor(editor, '@mods hello');
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      expect(mutationMock).not.toHaveBeenCalled();
      expect(q(document.body, '[role="dialog"]')).toBeNull();

      roleLoad.resolve({
        roles: [{ name: 'mods', isSystem: false, position: 10, pingable: false }]
      });

      await expect.element(getByRole('dialog', { name: 'Send mention' })).toBeInTheDocument();
      expect(mutationMock).not.toHaveBeenCalled();
    });

    it('asks for confirmation on parsed mentions when the role catalog fails to load', async () => {
      listRolesConnectMock.mockRejectedValueOnce(new Error('roles unavailable'));

      const { container, getByRole } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await vi.waitFor(() => expect(listRolesConnectMock).toHaveBeenCalledOnce());
      await typeInEditor(editor, '@mods hello');
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await expect.element(getByRole('dialog', { name: 'Send mention' })).toBeInTheDocument();
      expect(mutationMock).not.toHaveBeenCalled();
    });

    it('does not ask for confirmation for the implicit everyone role handle', async () => {
      listRolesConnectMock.mockResolvedValueOnce({
        roles: [{ name: 'everyone', isSystem: true, position: 0, pingable: false }]
      });

      const { container } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await vi.waitFor(() => expect(listRolesConnectMock).toHaveBeenCalledOnce());
      await tick();
      await typeInEditor(editor, '@everyone hello');
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input.body).toBe('@everyone hello');
    });

    it('leaves text and attachments in place when cancelling a role mention send', async () => {
      const { container, getByRole } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);
      const file = selectFirstAttachment(q(container, 'input[type="file"]') as HTMLInputElement);

      await expect.poll(() => q(container, 'img')).toBeTruthy();
      await typeInEditor(editor, '@all with attachment');
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await expect.element(getByRole('dialog', { name: 'Send mention' })).toBeInTheDocument();
      expect(mutationMock).not.toHaveBeenCalled();

      await userEvent.click(getByRole('button', { name: 'Cancel' }));

      await expect.element(editor).toMatchTextContent('@all with attachment');
      await expect.poll(() => q(container, 'img')).toBeTruthy();
      expect(mutationMock).not.toHaveBeenCalled();
      expect(file.name).toBe('paste.png');
    });

    it('restores text and attachments after a failed confirmed role mention send', async () => {
      mutationMock.mockResolvedValueOnce({ data: null, error: new Error('still nope') });

      const { container, getByRole } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);
      const file = selectFirstAttachment(q(container, 'input[type="file"]') as HTMLInputElement);

      await expect.poll(() => q(container, 'img')).toBeTruthy();
      await typeInEditor(editor, '@all will retry');
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await expect.element(getByRole('dialog', { name: 'Send mention' })).toBeInTheDocument();
      await userEvent.click(getByRole('button', { name: 'Send anyway' }));

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      await expect.element(editor).toMatchTextContent('@all will retry');
      await expect.poll(() => q(container, 'img')).toBeTruthy();
      expect(mutationMock.mock.calls[0][1].input.attachments).toEqual([file]);
      expect(getToasts().map((t) => t.message)).toContain('Failed to send message');
    });

    it('restores text and attachments after a failed post', async () => {
      mutationMock.mockResolvedValueOnce({ data: null, error: new Error('nope') });
      const { container } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);
      const file = selectFirstAttachment(q(container, 'input[type="file"]') as HTMLInputElement);

      await expect.poll(() => q(container, 'img')).toBeTruthy();
      await typeInEditor(editor, 'will retry');
      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      await expect.element(editor).toMatchTextContent('will retry');
      await expect.poll(() => q(container, 'img')).toBeTruthy();
      expect(mutationMock.mock.calls[0][1].input.attachments).toEqual([file]);
      expect(getToasts().map((t) => t.message)).toContain('Failed to send message');
    });
  });

  describe('link preview composer behavior', () => {
    beforeEach(usePreviewTimers);

    it('detects links in a restored draft without an editor input event', async () => {
      const url = 'https://example.com/restored';
      mockLinkPreview(url);
      sessionStorage.setItem('chatto:draft:restored-preview', `Look ${url}`);
      const { container } = await renderMessageComposer(
        { roomId: 'restored-preview' },
        { exactRoomId: true }
      );

      await findEditor(container);
      await advancePreviewDebounce();
      expect(fetchLinkPreviewConnectMock).toHaveBeenCalledOnce();
      await expect
        .element(q(container, '[data-testid="composer-link-preview"]'))
        .toBeInTheDocument();
      expect(sessionStorage.getItem('chatto:draft:restored-preview')).toBe(`Look ${url}`);
    });

    it('cancels pending preview detection when the composer unmounts', async () => {
      const rendered = await renderMessageComposer({ roomId: 'preview-unmount' });
      const editor = await findEditor(rendered.container);
      await typeInEditor(editor, 'https://example.com/unmounted');
      await rendered.unmount();

      await advancePreviewDebounce();
      expect(fetchLinkPreviewConnectMock).not.toHaveBeenCalled();
      expect(sessionStorage.getItem(`chatto:draft:${rendered.roomId}`)).toBe(
        'https://example.com/unmounted'
      );
    });

    it('retries the original request when a preview loads after a lost response', async () => {
      const url = 'https://example.com/late-preview';
      let finishPreview!: () => void;
      fetchLinkPreviewConnectMock.mockImplementationOnce(
        () =>
          new Promise((resolve) => {
            finishPreview = () =>
              resolve({
                url,
                previewToken: 'late-preview',
                title: 'Late preview',
                description: null,
                imageUrl: null,
                siteName: null,
                embedType: null,
                embedId: null,
                imageAssetId: null
              });
          })
      );
      mutationMock.mockResolvedValueOnce({ data: null, error: new Error('response lost') });
      const errorLog = vi.spyOn(console, 'error').mockImplementation(() => {});
      try {
        const { container } = await renderMessageComposer({ roomId: 'room_456' });
        const editor = await findEditor(container);
        await typeInEditor(editor, `Look ${url}`);
        await advancePreviewDebounce();
        expect(fetchLinkPreviewConnectMock).toHaveBeenCalledOnce();
        const send = q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement;
        send.click();
        await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
        await expect
          .poll(() => getToasts().some(({ message }) => message === 'Failed to send message'))
          .toBe(true);
        finishPreview();
        await expect.poll(() => q(container, '[data-testid="composer-link-preview"]')).toBeTruthy();
        send.click();
        await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledTimes(2));
        expect(createMessageConnectMock.mock.calls[1][0]).toBe(
          createMessageConnectMock.mock.calls[0][0]
        );
        expect(mutationMock.mock.calls[1][1].input.linkPreviewToken).toBeNull();
      } finally {
        errorLog.mockRestore();
      }
    });

    function mockLinkPreview(url: string) {
      fetchLinkPreviewConnectMock.mockResolvedValueOnce({
        url,
        previewToken: 'cht_LPpreviewtoken',
        title: 'Preview title',
        description: 'Preview description',
        imageUrl: null,
        siteName: 'Preview site',
        embedType: null,
        embedId: null,
        imageAssetId: 'asset_preview'
      });
    }

    it('fetches a non-message-link preview and sends it with the post mutation', async () => {
      const url = 'https://example.com/story';
      mockLinkPreview(url);
      const { container } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeInEditor(editor, `Look ${url}`);

      await advancePreviewDebounce();
      expect(fetchLinkPreviewConnectMock).toHaveBeenCalledOnce();
      await expect
        .element(q(container, '[data-testid="composer-link-preview"]'))
        .toBeInTheDocument();

      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input.linkPreviewToken).toBe('cht_LPpreviewtoken');
    });

    it('dismisses a fetched preview so it is not attached to the outgoing message', async () => {
      const url = 'https://example.com/dismiss';
      mockLinkPreview(url);
      const { container } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);

      await typeInEditor(editor, `Dismiss ${url}`);
      await advancePreviewDebounce();
      expect(fetchLinkPreviewConnectMock).toHaveBeenCalledOnce();
      (q(container, 'button[aria-label="Dismiss preview"]') as HTMLButtonElement).click();

      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      expect(mutationMock.mock.calls[0][1].input.linkPreviewToken).toBeNull();
    });
  });

  describe('attachment object URL lifecycle', () => {
    it('keeps a description with its attachment and sends it from composer memory', async () => {
      const { container, getByRole } = await renderMessageComposer({ roomId: 'room_456' });
      const file = selectFirstAttachment(q(container, 'input[type="file"]') as HTMLInputElement);
      await expect.poll(() => q(container, 'img')).toBeTruthy();

      const descriptionAction = q(
        container,
        'button[aria-label="Add description"]'
      ) as HTMLButtonElement;
      expect(descriptionAction.textContent?.trim()).toBe('');
      await userEvent.click(descriptionAction);
      const dialog = getByRole('dialog', { name: 'Attachment description' });
      await expect.element(dialog).toBeInTheDocument();
      const input = q(document.body, 'dialog[open] textarea') as HTMLTextAreaElement;
      await changeInputValue(input, '  A small chart.\nThe bar is blue.  ');
      await userEvent.click(getByRole('button', { name: 'Save' }));

      await expect
        .element(container.querySelector('img')!)
        .toHaveAttribute('alt', 'A small chart.\nThe bar is blue.');
      await userEvent.click(
        q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement
      );
      await vi.waitFor(() => expect(createMessageConnectMock).toHaveBeenCalledOnce());
      expect(createMessageConnectMock.mock.calls[0][0].attachmentDescriptions).toEqual([
        { file, description: 'A small chart.\nThe bar is blue.' }
      ]);
    });

    it('revokes object URLs when removing staged files', async () => {
      const { container } = await renderMessageComposer({ roomId: 'room_456' });
      selectFirstAttachment(q(container, 'input[type="file"]') as HTMLInputElement);
      await expect.poll(() => q(container, 'img')).toBeTruthy();

      (q(container, 'button[aria-label="Remove paste.png"]') as HTMLButtonElement).click();

      expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:test');
      await vi.waitFor(() => expect(q(container, 'img')).toBeNull());
    });

    it('revokes object URLs after a successful send', async () => {
      const { container } = await renderMessageComposer({ roomId: 'room_456' });
      const editor = await findEditor(container);
      selectFirstAttachment(q(container, 'input[type="file"]') as HTMLInputElement);
      await typeInEditor(editor, 'with file');

      (q(container, 'button[aria-label="Send: Send message"]') as HTMLButtonElement).click();

      await vi.waitFor(() => expect(mutationMock).toHaveBeenCalledOnce());
      await vi.waitFor(() => expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:test'));
      await vi.waitFor(() => expect(q(container, 'img')).toBeNull());
    });
  });

  describe('accessibility', () => {
    it('attachment button has title attribute', async () => {
      const { container } = await renderMessageComposer({ roomId: 'room_456' });

      await expect
        .element(q(container, 'button[title="Attach file"]'))
        .toHaveAttribute('title', 'Attach file');
    });

    it('send button title describes the action', async () => {
      const { container } = await renderMessageComposer({ roomId: 'room_456' });
      await findEditor(container);

      expect(q(container, 'button[aria-label="Send: Send message"]')?.getAttribute('title')).toBe(
        'Send message'
      );
    });
  });
});

// Keep the asset version observable without contacting a server.
vi.mock('@chatto/client/util/assetUrls', async (original) => ({
  ...(await original<typeof import('@chatto/client/util/assetUrls')>()),
  emojiAssetUrl: (path: string) =>
    'data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw==#' + path
}));
