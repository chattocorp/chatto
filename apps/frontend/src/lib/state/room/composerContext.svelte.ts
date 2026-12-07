import { createContext, untrack } from 'svelte';
import type { AccountNameIdentity } from '@chatto/client/timeline/accountName';

// ---------------------------------------------------------------------------
// EditState — tracks which message is being edited
// ---------------------------------------------------------------------------

export class EditState {
  eventId = $state<string | null>(null);
  originalBody = $state('');
  threadRootEventId = $state<string | null>(null);
  channelEchoEventId = $state<string | null>(null);
  canAddChannelEcho = $state(false);
  /** Whether this edit may remove the reply's existing channel echo. */
  canRemoveChannelEcho = $state(false);

  startEdit(eventId: string, body: string, options: EditMessageOptions = {}) {
    this.eventId = eventId;
    this.originalBody = body;
    this.threadRootEventId = options.threadRootEventId ?? null;
    this.channelEchoEventId = options.channelEchoEventId ?? null;
    this.canAddChannelEcho = options.canAddChannelEcho ?? false;
    this.canRemoveChannelEcho = options.canRemoveChannelEcho ?? false;
  }

  cancelEdit() {
    this.eventId = null;
    this.originalBody = '';
    this.threadRootEventId = null;
    this.channelEchoEventId = null;
    this.canAddChannelEcho = false;
    this.canRemoveChannelEcho = false;
  }
}

// ---------------------------------------------------------------------------
// ReplyState — tracks which message the user is replying to (in-room reply)
// ---------------------------------------------------------------------------

export class ReplyState {
  messageEventId = $state<string | null>(null);
  actorDisplayName = $state('');
  /** Identity of the reply target, used only for presentation. */
  actorIdentity = $state<AccountNameIdentity | undefined>();
  excerpt = $state('');

  startReply(
    messageEventId: string,
    actorDisplayName: string,
    excerpt: string,
    actorIdentity?: AccountNameIdentity
  ) {
    this.messageEventId = messageEventId;
    this.actorDisplayName = actorDisplayName;
    this.actorIdentity = actorIdentity;
    this.excerpt = excerpt;
  }

  cancelReply() {
    this.messageEventId = null;
    this.actorDisplayName = '';
    this.actorIdentity = undefined;
    this.excerpt = '';
  }
}

// ---------------------------------------------------------------------------
// QuoteInsertionState — one-shot requests to insert selected reply quotes
// ---------------------------------------------------------------------------

export type QuoteInsertionRequest = {
  id: number;
  text: QuoteInsertionContent;
};

export type SelectedQuoteBlock = {
  quoteDepth: number;
  text: string;
};

export type QuoteInsertionContent = string | SelectedQuoteBlock[];

export class QuoteInsertionState {
  request = $state<QuoteInsertionRequest | null>(null);
  private nextRequestId = 1;

  requestInsertQuote(text: QuoteInsertionContent) {
    const quoteText =
      typeof text === 'string'
        ? text.trim()
        : text
            .map((block) => ({ ...block, text: block.text.trim() }))
            .filter((block) => block.text.length > 0);
    if (typeof quoteText === 'string' ? !quoteText : quoteText.length === 0) return;

    this.request = {
      id: this.nextRequestId++,
      text: quoteText
    };
  }
}

// ---------------------------------------------------------------------------
// LastEditableMessageContext — finder for up-arrow-to-edit
// ---------------------------------------------------------------------------

export type EditMessageOptions = {
  threadRootEventId?: string | null;
  channelEchoEventId?: string | null;
  canAddChannelEcho?: boolean;
  /** Removal authority is separate from author-only echo creation. */
  canRemoveChannelEcho?: boolean;
};
export type EditableMessage = { eventId: string; body: string } & EditMessageOptions;
export type FindLastEditableMessage = () => EditableMessage | null;

export class LastEditableMessageContext {
  private finder: FindLastEditableMessage | null = null;

  setFinder(fn: FindLastEditableMessage) {
    this.finder = fn;
  }

  getLastEditableMessage(): EditableMessage | null {
    return this.finder?.() ?? null;
  }
}

// ---------------------------------------------------------------------------
// ScrollState — scroll-to-bottom coordination between composer and event list
// ---------------------------------------------------------------------------

export class ScrollState {
  scrollRequestCounter = $state(0);

  requestScrollToBottom() {
    this.scrollRequestCounter++;
  }
}

// ---------------------------------------------------------------------------
// JumpToMessageState — jump to a specific message in the event list
// ---------------------------------------------------------------------------

import { JumpToMessageState } from './jumpState';
export { JumpToMessageState };

// ---------------------------------------------------------------------------
// ComposerContext — bundles per-pane state (one per ConversationPane)
// ---------------------------------------------------------------------------

export class ComposerContext {
  /** Focus the mounted composer after the current UI update. Cleared on unmount. */
  focus?: () => void;
  readonly editState = new EditState();
  readonly #localReply = new ReplyState();
  readonly quoteInsertionState = new QuoteInsertionState();
  readonly lastEditableMessage = new LastEditableMessageContext();
  readonly jumpState = new JumpToMessageState();
  readonly scrollState = new ScrollState();

  /** Select reply state from the current destination, or keep local state for standalone panes. */
  constructor(private readonly getReplyState?: () => ReplyState) {}

  /** The current room or thread draft's reply target. */
  get replyState(): ReplyState {
    return this.getReplyState?.() ?? this.#localReply;
  }

  /**
   * Called after each reply request from {@link startReply}, also a repeated
   * one for the same message. The pane that shows the composer sets it.
   */
  onReplyStart?: () => void;

  /**
   * Reply to a message in the current draft because the viewer asked for it.
   * A restored draft sets its reply target without this call.
   */
  startReply(...args: Parameters<ReplyState['startReply']>): void {
    this.replyState.startReply(...args);
    // A caller can run in an effect. The callback's reads belong to the pane.
    untrack(() => this.onReplyStart?.());
  }
}

export const [getComposerContext, setComposerContext] = createContext<ComposerContext>();

/**
 * Create the composer context and set it in Svelte context.
 * ConversationPane calls it during initialization, before its children render.
 * The optional selector reads the current room/thread so reply state follows navigation.
 */
export function createComposerContext(getReplyState?: () => ReplyState): ComposerContext {
  const ctx = new ComposerContext(getReplyState);
  setComposerContext(ctx);
  return ctx;
}
