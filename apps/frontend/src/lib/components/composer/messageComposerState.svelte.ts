import { onDestroy, tick, untrack, type Snippet } from 'svelte';
import { SvelteSet } from 'svelte/reactivity';
import type { TimelineEventView } from '@chatto/client/timeline/timelineEvents';
import type {
  ComposerContext,
  QuoteInsertionContent,
  RoomMember,
  RoomMembersStore
} from '$lib/state/room';
import type { MentionRolesStore } from '@chatto/client/server/mentionRoles';
import type { RoomUnreadStore } from '$lib/state/server/roomUnread';
import type { EmojiSource } from '$lib/markdownCustomEmojis';
import type { ServerInfoState } from '@chatto/client/server/state';
import type { createMessageAPI, UpdateMessageInput } from '@chatto/client/api/messages';
import type { createLinkPreviewAPI } from '@chatto/client/api/linkPreviews';
import { hasVisibleContent } from '$lib/validation';
import { shouldAutoFocus } from '$lib/utils/shouldAutoFocus';
import { prefersTouchActions } from '$lib/utils/inputCapabilities';
import type { ComposerSendMode } from '$lib/state/userPreferences.svelte';
import { useDebounce } from '$lib/hooks/useDebounce.svelte';
import { toast } from '$lib/ui/toast';
import { m } from '$lib/i18n/messages';
import { MAX_MESSAGE_ATTACHMENTS } from '@chatto/client/util/attachmentUpload';
import { AttachmentsState } from './attachments.svelte';
import { AutocompleteState, type MentionRole } from './autocomplete.svelte';
import { DraftState, draftKey, newTopicDraftKey } from './draft.svelte';
import {
  emptyComposerIndentState,
  type ComposerEditorApi,
  type ComposerFormattingState,
  type ComposerIndentState
} from './editorTypes';
import { LinkPreviewState } from './linkPreviews.svelte';
import { ComposerSubmissionState, type PreparedPost } from './submission.svelte';
import type { DraftReplies } from '$lib/state/server/draftReplies';

const emptyFormattingState: ComposerFormattingState = {
  bold: false,
  italic: false,
  underline: false,
  strikethrough: false,
  inlineCode: false,
  heading: false,
  bulletList: false,
  orderedList: false,
  blockquote: false,
  codeBlock: false
};

export type MessageComposerApi = {
  addFiles: (files: File[]) => void;
  focus: () => void;
  insertQuote: (text: QuoteInsertionContent) => void;
};

/** The newest room root, when it has a thread the composer can suggest. */
export type LatestThreadRootCandidate = {
  threadRootEventId: string;
  /** Epoch milliseconds after which the composer stops suggesting the thread. */
  expiresAt: number;
};

/** A composer that starts a titled topic in a Forum room (FDR-070). */
export type NewTopicComposer = {
  /**
   * The normalized title to send, or null when the title is not valid. When
   * it returns null, the owner shows the validation error and the composer
   * does not send.
   */
  validateTitle: () => string | null;
};

export type MessageComposerProps = {
  roomId: string;
  inThread?: string;
  placeholder?: string;
  canPost?: boolean;
  canAttach?: boolean;
  slowModeSeconds?: number;
  slowModeNextPostAt?: string | null;
  slowModeBypassed?: boolean;
  autoFocus?: boolean;
  onReady?: (api: MessageComposerApi) => void;
  onTyping?: () => void;
  onMessageSent?: (event: TimelineEventView | null) => void;
  onEscape?: () => void;
  showAlsoSendToChannel?: boolean;
  /** Use direct-message copy for the room-timeline echo control. */
  echoToConversation?: boolean;
  showCreateThread?: boolean;
  createThreadRequired?: boolean;
  /**
   * Post a new Forum topic: every send starts a thread with the owner's title.
   * The draft has its own key, apart from the room draft.
   */
  newTopic?: NewTopicComposer;
  /**
   * `post` writes a longer post, such as the first post of a Forum topic:
   * Enter adds a line, Cmd/Ctrl+Enter sends, the formatting toolbar stays
   * visible, the editor starts about eleven lines high and grows, and a
   * labeled button sends.
   * `chat` follows the viewer's composer preferences.
   */
  variant?: 'chat' | 'post';
  /** Label of the send button in the `post` variant. */
  submitLabel?: string;
  /**
   * Show a Cancel button before the send button in the `post` variant. The
   * draft stays; the owner decides where Cancel leads.
   */
  onCancel?: () => void;
  /**
   * Drop the composer's outer padding, so that its edges line up with other
   * fields of the column it sits in, such as a new topic's title.
   */
  flush?: boolean;
  createThreadDefault?: boolean;
  threadsEncouraged?: boolean;
  /** Users that rank first in @mention autocomplete, such as thread participants. */
  mentionPriorityUserIds?: ReadonlySet<string>;
  /**
   * The latest room thread to suggest above a room draft. The composer reads it
   * reactively and hides the suggestion after `expiresAt`.
   */
  getLatestThreadRootCandidate?: () => LatestThreadRootCandidate | null;
  /** Opens the suggested thread after the composer moved the room draft into it. */
  onOpenLatestThread?: (threadRootEventId: string) => void;
  onThreadMessageSent?: (threadRootEventId: string, event: TimelineEventView | null) => void;
  /**
   * Inline status badges, such as the typing indicator. The composer places
   * them before slow mode in a shared row on the input edge. Content must
   * shrink to fit; it must not position itself absolutely. The disabled-input
   * dimming does not apply to this row.
   */
  inputStatus?: Snippet;
};

type MessageComposerDependencies = {
  draftReplies: DraftReplies;
  getRoomId: () => string;
  getThreadRootEventId: () => string | undefined;
  getCanPost: () => boolean;
  getCanAttach: () => boolean;
  getSlowModeBlocked: () => boolean;
  /** Draw attention to the cooldown after an explicit blocked send attempt. */
  onSlowModeBlocked?: () => void;
  getCanCreateThread: () => boolean;
  getCreateThreadRequired: () => boolean;
  getCreateThreadDefault: () => boolean;
  getNewTopic?: () => NewTopicComposer | undefined;
  getAutoFocus: () => boolean;
  getComposerSendMode: () => ComposerSendMode;
  getPlaceholder: () => string | undefined;
  getOnReady: () => MessageComposerProps['onReady'];
  getCallbacks: () => Pick<
    MessageComposerProps,
    'onTyping' | 'onMessageSent' | 'onThreadMessageSent' | 'onEscape'
  >;
  onPostError?: (error: unknown) => boolean;
  context: ComposerContext;
  getMembers: () => RoomMember[];
  /** Read current account access state when rendering or selecting a mention. */
  isUserDeactivated?: (userId: string) => boolean;
  getMentionPriorityUserIds: () => ReadonlySet<string> | undefined;
  membersStore: RoomMembersStore;
  mentionRolesStore: MentionRolesStore;
  emojiSource?: EmojiSource;
  serverInfo: ServerInfoState;
  roomUnreadStore: RoomUnreadStore;
  getMessageAPI: () => ReturnType<typeof createMessageAPI>;
  getLinkPreviewAPI: () => ReturnType<typeof createLinkPreviewAPI>;
};

export function bodyForSend(text: string): string {
  const normalized = text.replace(/\n{3,}/g, '\n\n');
  const hasStructuralBody = normalized
    .split('\n')
    .some((line) => /^ {0,3}(?:#{1,6}|[-*]|\d{1,9}[.)]|>)[ \t]$/.test(line));
  return hasStructuralBody ? normalized : text.trim().replace(/\n{3,}/g, '\n\n');
}

/**
 * Owns the state transitions for one mounted room or thread composer.
 *
 * The Svelte component remains the DOM and context boundary. This class keeps
 * draft, edit, autocomplete, attachment, preview, and submission transitions
 * together so every reset follows the same path.
 */
export class MessageComposerState {
  message = $state('');
  editorApi = $state.raw<ComposerEditorApi | null>(null);
  fileInputElement = $state<HTMLInputElement>();
  formattingState = $state<ComposerFormattingState>({ ...emptyFormattingState });
  indentState = $state<ComposerIndentState>({ ...emptyComposerIndentState });
  alsoSendToChannel = $state(false);
  createThread = $state(false);
  mentionSearchMembers = $state.raw<RoomMember[]>([]);

  readonly draft = new DraftState();
  readonly attachments: AttachmentsState;
  readonly linkPreviews: LinkPreviewState;
  readonly autocomplete: AutocompleteState;
  readonly submission: ComposerSubmissionState;

  readonly #dependencies: MessageComposerDependencies;
  readonly #mentionSearchDebounce = useDebounce();
  #mentionSearchRequestId = 0;
  #editSeededForEvent = '';
  #autocompleteRoomId = '';
  #insertedQuoteRequestId = 0;
  #focusRequested = false;
  #threadCreationPolicyKey = '';
  #cancelPreviewDetection: (() => void) | undefined;

  constructor(dependencies: MessageComposerDependencies) {
    this.#dependencies = dependencies;
    dependencies.context.focus = () => this.focus();
    onDestroy(() => {
      dependencies.context.focus = undefined;
      this.#cancelPreviewDetection?.();
      this.attachments.cancelVideoPreparation();
      this.draft.stashFiles(this.attachments.filesWithUrls);
    });
    this.attachments = new AttachmentsState(() => dependencies.serverInfo);
    this.linkPreviews = new LinkPreviewState(dependencies.getLinkPreviewAPI);
    this.autocomplete = new AutocompleteState(() => this.editorApi, {
      rooms: true,
      emojiSource: dependencies.emojiSource
    });
    this.submission = new ComposerSubmissionState({
      getAPI: dependencies.getMessageAPI,
      getMentionRoleStatus: () => dependencies.mentionRolesStore.status,
      loadMentionRoles: () => dependencies.mentionRolesStore.load(),
      getMentionRoleNames: () => this.mentionRoles.map((role) => role.name),
      onPostSuccess: (post, event) => this.#handlePostSuccess(post, event),
      onPostError: dependencies.onPostError
    });

    void dependencies.mentionRolesStore.load();
    this.#synchronizeMentionSearch();
    this.#synchronizeDraft();
    this.#synchronizeAttachmentPermission();
    this.#synchronizeThreadCreationPolicy();
    this.#synchronizeAutoFocus();
    this.#synchronizeQuoteInsertion();
    this.#synchronizePublicApi();
  }

  get editState() {
    return this.#dependencies.context.editState;
  }

  get isEditing(): boolean {
    return this.editState.eventId !== null;
  }

  get mentionRoles(): MentionRole[] {
    return this.#dependencies.mentionRolesStore.roles;
  }

  get mentionPriorityUserIds(): ReadonlySet<string> | undefined {
    return this.#dependencies.getMentionPriorityUserIds();
  }

  get mentionCandidates(): RoomMember[] {
    const active = (member: RoomMember) =>
      !(this.#dependencies.isUserDeactivated?.(member.id) ?? member.deactivated);
    const members = this.#dependencies.getMembers().filter(active);
    if (this.mentionSearchMembers.length === 0) return members;
    const loadedIds = new SvelteSet(members.map((member) => member.id));
    return [
      ...members,
      ...this.mentionSearchMembers.filter((member) => !loadedIds.has(member.id) && active(member))
    ];
  }

  get draftKey(): string {
    if (this.#dependencies.getNewTopic?.()) return newTopicDraftKey(this.#dependencies.getRoomId());
    return draftKey(this.#dependencies.getRoomId(), this.#dependencies.getThreadRootEventId());
  }

  get currentPlaceholder(): string {
    return this.isEditing
      ? m('composer.editing_placeholder')
      : (this.#dependencies.getPlaceholder() ?? m('composer.placeholder'));
  }

  get testid(): string {
    return this.#dependencies.getThreadRootEventId() ? 'thread-reply-input' : 'message-input';
  }

  get showEditEchoToggle(): boolean {
    return (
      this.isEditing &&
      this.editState.threadRootEventId !== null &&
      (this.editState.channelEchoEventId !== null
        ? this.editState.canRemoveChannelEcho
        : this.editState.canAddChannelEcho)
    );
  }

  /** A send only makes the editor read-only, so it keeps the on-screen keyboard. */
  get editorEditable(): boolean {
    return this.#dependencies.getCanPost() || this.isEditing;
  }

  get inputDisabled(): boolean {
    return this.submission.loading || !this.editorEditable;
  }

  get hasSendableAttachments(): boolean {
    return this.#dependencies.getCanAttach() && this.attachments.selectedFiles.length > 0;
  }

  /**
   * Moves the room draft, with its attachments, into the draft of the given
   * thread. The thread composer loads it when the thread opens. Call only when
   * `canSubmit` is true, so no attachment is still being prepared.
   */
  moveDraftToThread(threadRootEventId: string): void {
    const targetKey = draftKey(this.#dependencies.getRoomId(), threadRootEventId);
    this.draft.appendTo(targetKey, this.message, this.attachments.takeAll());
    this.draft.clearText();
    this.#resetEditor();
    this.linkPreviews.clear();
  }

  /** Allow send attempts during cooldown so submit can explain the block. */
  get canSubmit(): boolean {
    return (
      !this.submission.loading &&
      !this.submission.roleMentionCheckLoading &&
      !this.inputDisabled &&
      this.attachments.pendingCount === 0 &&
      (hasVisibleContent(this.message) || this.hasSendableAttachments || this.isEditing)
    );
  }

  handleFileSelect(event: Event): void {
    const input = event.target as HTMLInputElement;
    if (!this.#dependencies.getCanAttach() || this.inputDisabled) {
      input.value = '';
      return;
    }
    if (input.files) void this.attachments.stageFiles(Array.from(input.files));
    input.value = '';
  }

  async addFiles(files: File[]): Promise<void> {
    if (!this.#dependencies.getCanAttach() || this.inputDisabled) return;
    await this.attachments.stageFiles(files);
  }

  /** Commit the complete text and prepared images together, using the current room limits. */
  acceptShare(text: string, files: File[]): boolean {
    if (
      this.inputDisabled ||
      this.isEditing ||
      (files.length && !this.#dependencies.getCanAttach())
    ) {
      toast.error(m('common.action_unavailable'));
      return false;
    }
    if (files.length > this.attachments.availableSlots) {
      toast.error(m('composer.upload.too_many', { max: MAX_MESSAGE_ATTACHMENTS }));
      return false;
    }
    if (this.attachments.validateFiles(files).length !== files.length) return false;

    const items = this.attachments.filesToPreviewItems(files);
    if (text) {
      const previous = this.message;
      const message = previous ? previous + '\n\n' + text : text;
      try {
        this.editorApi?.setContent(message);
        this.#setMessage(message);
      } catch (error) {
        for (const item of items) URL.revokeObjectURL(item.url);
        this.editorApi?.setContent(previous);
        throw error;
      }
    }
    this.attachments.filesWithUrls = [...this.attachments.filesWithUrls, ...items];
    this.focus();
    return true;
  }

  focus(): void {
    if (this.inputDisabled) return;
    const api = this.editorApi;
    if (!api) {
      this.#focusRequested = true;
      return;
    }

    this.#focusRequested = false;
    // Let the action sheet unmount and restore its old focus before focusing the editor.
    tick().then(() => {
      if (this.editorApi === api && !this.inputDisabled) api.focus();
    });
  }

  insertQuote(text: QuoteInsertionContent): void {
    tick().then(() => this.editorApi?.insertQuote(text));
  }

  handlePaste(event: ClipboardEvent): boolean {
    if (this.isEditing || this.inputDisabled) return false;
    const items = event.clipboardData?.items;
    if (!items) return false;

    const files = Array.from(items)
      .filter((item) => item.type.startsWith('image/'))
      .map((item) => item.getAsFile())
      .filter((file): file is File => file !== null);
    if (files.length === 0) return false;
    if (this.#dependencies.getCanAttach()) void this.attachments.stageFiles(files);
    return true;
  }

  async submit(): Promise<void> {
    if (
      this.submission.loading ||
      this.submission.roleMentionCheckLoading ||
      this.submission.roleMentionConfirmationLoading ||
      this.submission.pendingRoleMentionConfirmation ||
      this.inputDisabled ||
      this.attachments.pendingCount > 0
    ) {
      return;
    }
    if (!this.isEditing && this.#dependencies.getSlowModeBlocked()) {
      this.#dependencies.onSlowModeBlocked?.();
      this.focus();
      return;
    }
    await (this.isEditing ? this.#editMessage() : this.#createMessage());
  }

  cancelEdit(): void {
    this.#resetEditor();
    this.editState.cancelEdit();
  }

  handleEditorKeyDown(event: KeyboardEvent): boolean {
    if (this.submission.loading) {
      // The editor keeps focus during a send. Swallow plain keys, so they can
      // neither edit the draft nor start an edit. Let shortcuts, Tab, Escape,
      // and IME input through.
      const passThrough =
        event.isComposing ||
        event.ctrlKey ||
        event.metaKey ||
        ['Tab', 'Escape'].includes(event.key);
      return !passThrough;
    }
    if (this.autocomplete.emoji?.query && this.autocomplete.emojiRef?.handleKeyDown(event)) {
      return true;
    }
    if (this.autocomplete.mention?.query && this.autocomplete.mentionRef?.handleKeyDown(event)) {
      return true;
    }
    if (this.autocomplete.room && this.autocomplete.roomRef?.handleKeyDown(event)) {
      return true;
    }
    if (event.key === 'Enter' && this.#handleEnter(event)) return true;
    if (event.key === 'Escape' && this.#handleEscape()) return true;
    if (event.key === 'ArrowUp' && this.#editLastMessage()) return true;
    return false;
  }

  handleEditorUpdate(text: string): void {
    const changed = text !== this.message;
    this.#setMessage(text);
    if (changed) this.#dependencies.getCallbacks().onTyping?.();
    this.autocomplete.update();
  }

  handleEditorReady(api: ComposerEditorApi): void {
    this.editorApi = api;
    if (this.message) api.setContent(this.message);
    if (this.#focusRequested) this.focus();
  }

  handleEditorDestroyed(api: ComposerEditorApi): void {
    if (this.editorApi === api) this.editorApi = null;
  }

  #synchronizeMentionSearch(): void {
    $effect(() => {
      const query = this.autocomplete.mention?.query ?? null;
      const requestId = ++this.#mentionSearchRequestId;
      this.#mentionSearchDebounce.cancel();
      this.mentionSearchMembers = [];
      if (!query) {
        return;
      }
      this.#mentionSearchDebounce.run(() => {
        void this.#dependencies.membersStore.searchMembers(query).then((results) => {
          if (requestId === this.#mentionSearchRequestId) this.mentionSearchMembers = results;
        });
      }, 150);
    });
  }

  /** Apply a route or edit transition once, before the editor receives its text. */
  #synchronizeDraft(): void {
    $effect(() => {
      const roomId = this.#dependencies.getRoomId();
      if (this.#autocompleteRoomId !== roomId) {
        this.#autocompleteRoomId = roomId;
        this.autocomplete.resetForRoom();
      }
      const key = this.draftKey;
      const changedDraft = this.draft.key !== key;
      if (changedDraft && this.draft.key) {
        // Transfer the old draft's files once. Later attachment edits belong
        // to the new draft and must not retrigger this route transition.
        this.draft.stashFiles(untrack(() => this.attachments.filesWithUrls));
        if (this.isEditing) this.#dropEdit();
      }

      const eventId = this.editState.eventId;
      if (eventId) {
        if (this.#editSeededForEvent === eventId) return;
        if (changedDraft) this.draft.switchKey(key);
        this.#editSeededForEvent = eventId;
        this.autocomplete.reset();
        this.draft.clearText();
        const originalBody = this.editState.originalBody;
        this.#setMessage(originalBody);
        this.alsoSendToChannel = this.editState.channelEchoEventId !== null;
        const api = this.editorApi;
        api?.setContent(originalBody);
        tick().then(() => api?.focus('end'));
        this.attachments.clear();
        this.linkPreviews.clear();
        return;
      }

      if (!changedDraft && !this.#editSeededForEvent) return;
      if (this.#editSeededForEvent) this.#resetEditor();
      this.#editSeededForEvent = '';
      const draftMessage = this.draft.switchKey(key);
      this.#setMessage(draftMessage);
      this.editorApi?.setContent(draftMessage);
      this.attachments.restore(untrack(() => this.draft.takeFiles()));
    });
  }

  /** Apply text changes together, including restored drafts and editor commands. */
  #setMessage(text: string): void {
    if (!this.isEditing) this.draft.persistText(text);
    this.message = text;
    this.#cancelPreviewDetection = this.linkPreviews.scheduleDetection(text, this.isEditing);
  }

  #synchronizeAttachmentPermission(): void {
    $effect(() => {
      if (
        !this.#dependencies.getCanAttach() &&
        (this.attachments.filesWithUrls.length > 0 || this.attachments.pendingCount > 0)
      ) {
        this.attachments.clear();
      }
    });
  }

  #synchronizeThreadCreationPolicy(): void {
    $effect(() => {
      const roomId = this.#dependencies.getRoomId();
      const canCreateThread = this.#dependencies.getCanCreateThread();
      const required = this.#dependencies.getCreateThreadRequired();
      const defaultEnabled = this.#dependencies.getCreateThreadDefault();
      const policyKey = `${roomId}\u0000${canCreateThread}\u0000${required}\u0000${defaultEnabled}`;
      if (policyKey === this.#threadCreationPolicyKey) return;
      this.#threadCreationPolicyKey = policyKey;
      this.createThread = canCreateThread && !required && defaultEnabled;
    });
  }

  #synchronizeAutoFocus(): void {
    // Scalar derived values filter parent updates that do not change the target.
    const destination = $derived(this.draftKey);
    const reply = $derived(this.#dependencies.context.replyState.messageEventId);
    const autoFocus = $derived(this.#dependencies.getAutoFocus());
    const target = $derived({ destination, reply, autoFocus, api: this.editorApi });
    let focusedTarget: typeof target | null = null;

    // Availability can defer initial focus, but cannot focus the same target twice.
    $effect(() => {
      const current = target;
      const api = current.api;
      if (
        current === focusedTarget ||
        !current.autoFocus ||
        !api ||
        !shouldAutoFocus() ||
        this.inputDisabled
      ) {
        return;
      }
      focusedTarget = current;
      untrack(() => api.focus());
    });
  }

  #synchronizeQuoteInsertion(): void {
    $effect(() => {
      const request = this.#dependencies.context.quoteInsertionState.request;
      const api = this.editorApi;
      if (!request || !api || request.id === this.#insertedQuoteRequestId) return;
      this.#insertedQuoteRequestId = request.id;
      // Let the message action sheet close before the editor takes focus.
      this.insertQuote(request.text);
    });
  }

  #synchronizePublicApi(): void {
    $effect(() => {
      const onReady = this.#dependencies.getOnReady();
      untrack(() => {
        onReady?.({
          addFiles: (files) => void this.addFiles(files),
          focus: () => this.focus(),
          insertQuote: (text) => this.insertQuote(text)
        });
      });
    });
  }

  #resetEditor(): void {
    this.autocomplete.reset();
    this.#setMessage('');
    this.alsoSendToChannel = false;
    this.createThread =
      this.#dependencies.getCanCreateThread() &&
      !this.#dependencies.getCreateThreadRequired() &&
      this.#dependencies.getCreateThreadDefault();
    this.editorApi?.setContent('');
  }

  #handlePostSuccess(post: PreparedPost, event: TimelineEventView | null): void {
    const activeDraftWasSent = this.draftKey === post.draftKey;
    const stashedFiles = this.draft.discardFiles(post.draftKey);
    this.draft.clearText(post.draftKey);
    this.#dependencies.draftReplies.clearDraft(post.draftKey);
    if (activeDraftWasSent) {
      const api = this.editorApi;
      this.#resetEditor();
      this.attachments.clear();
      this.linkPreviews.clear();
      // Request the scroll before the store gets the event. In a historical window
      // the request clears the rows and reloads, and the store keeps later events.
      this.#dependencies.context.scrollState.requestScrollToBottom();
      const callbacks = this.#dependencies.getCallbacks();
      if (post.threadRootEventId && callbacks.onThreadMessageSent) {
        callbacks.onThreadMessageSent(post.threadRootEventId, event);
      } else {
        callbacks.onMessageSent?.(event);
      }
      this.#dependencies.context.replyState.cancelReply();
      // Submission clears loading after this callback. Wait for that before
      // restoring the caret, for example after a send from the focused Send button.
      void tick().then(() => {
        if (
          api &&
          this.editorApi === api &&
          this.draftKey === post.draftKey &&
          !this.inputDisabled
        ) {
          api.focus();
        }
      });
    } else {
      for (const { url } of stashedFiles) URL.revokeObjectURL(url);
    }
    this.#dependencies.roomUnreadStore.setRoomUnread(post.roomId, false);
  }

  /** Cancels the edit without the edit-exit reset, which would clear the new draft. */
  #dropEdit(): void {
    this.#editSeededForEvent = '';
    this.alsoSendToChannel = false;
    this.editState.cancelEdit();
  }

  async #createMessage(): Promise<void> {
    const bodyToSend = bodyForSend(this.message);
    const filesToSend = this.hasSendableAttachments ? [...this.attachments.selectedFiles] : null;
    if (!hasVisibleContent(bodyToSend) && !filesToSend) return;
    const newTopic = this.#dependencies.getNewTopic?.();
    const threadTitle = newTopic ? newTopic.validateTitle() : null;
    if (newTopic && threadTitle === null) return;

    const post: PreparedPost = {
      draftKey: this.draftKey,
      roomId: this.#dependencies.getRoomId(),
      bodyToSend,
      filesToSend,
      attachmentDescriptions: this.attachments.descriptions,
      threadRootEventId: this.#dependencies.getThreadRootEventId() ?? null,
      inReplyTo: this.#dependencies.context.replyState.messageEventId,
      linkPreviewToken: this.linkPreviews.buildToken(),
      alsoSendToChannel: this.alsoSendToChannel,
      createThread:
        !!newTopic ||
        this.#dependencies.getCreateThreadRequired() ||
        (this.#dependencies.getCanCreateThread() &&
          !this.#dependencies.getThreadRootEventId() &&
          this.createThread),
      ...(threadTitle !== null ? { threadTitle } : {})
    };
    await this.submission.requestPost(post);
  }

  async #editMessage(): Promise<void> {
    const body = bodyForSend(this.message);
    const echoStateChanged =
      this.showEditEchoToggle &&
      this.alsoSendToChannel !== (this.editState.channelEchoEventId !== null);
    if (!body && !(this.editState.originalBody === '' && echoStateChanged)) {
      toast.error(m('composer.edit_empty'));
      return;
    }
    const eventId = this.editState.eventId;
    if (!eventId) return;
    const input: UpdateMessageInput = {
      roomId: this.#dependencies.getRoomId(),
      eventId
    };
    if (body) input.body = body;
    // Omit unchanged placement so text edits do not request echo authority.
    if (echoStateChanged) input.alsoSendToChannel = this.alsoSendToChannel;
    const api = this.editorApi;
    const draftKey = this.draftKey;
    const saved = await this.submission.editMessage(input);
    // A room or thread switch can cancel the edit while its save is in flight.
    // Keep any draft or edit that has since taken its place.
    if (!saved || this.draftKey !== draftKey || this.editState.eventId !== eventId) return;
    this.cancelEdit();
    // Submission has cleared loading, so the editor accepts input again.
    if (api && this.editorApi === api && !this.inputDisabled) {
      api.focus();
    }
  }

  #handleEnter(event: KeyboardEvent): boolean {
    if (event.isComposing) return false;
    if (event.shiftKey || event.altKey) return false;

    const usesModifier = event.metaKey || event.ctrlKey;
    if (this.#dependencies.getComposerSendMode() === 'modifier-enter') {
      if (!usesModifier) return false;
      if (!event.repeat && this.canSubmit) void this.submit();
      return true;
    }

    if (usesModifier) {
      this.editorApi?.performEnter();
      return true;
    }
    if (prefersTouchActions()) return false;
    if (!event.repeat && this.canSubmit) void this.submit();
    return true;
  }

  #handleEscape(): boolean {
    if (this.isEditing) {
      this.cancelEdit();
      return true;
    }
    const callbacks = this.#dependencies.getCallbacks();
    const replyState = this.#dependencies.context.replyState;
    if (replyState.messageEventId) {
      replyState.cancelReply();
      return true;
    }
    if (callbacks.onEscape) {
      callbacks.onEscape();
      return true;
    }
    return false;
  }

  #editLastMessage(): boolean {
    if (
      this.isEditing ||
      (this.editorApi?.getText() ?? '').trim() !== '' ||
      !this.#dependencies.context.lastEditableMessage
    ) {
      return false;
    }
    const message = this.#dependencies.context.lastEditableMessage.getLastEditableMessage();
    if (!message) return false;
    this.editState.startEdit(message.eventId, message.body, {
      threadRootEventId: message.threadRootEventId,
      channelEchoEventId: message.channelEchoEventId,
      canAddChannelEcho: message.canAddChannelEcho,
      canRemoveChannelEcho: message.canRemoveChannelEcho
    });
    return true;
  }
}
