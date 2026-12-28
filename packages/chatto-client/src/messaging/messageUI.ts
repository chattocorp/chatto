/** Message UI request helpers shared by API-key integrations and connected clients. */
import { Code, ConnectError, type Client } from '@connectrpc/connect';
import type { MessageService } from '@chatto/api-types/api/v1/messages_connect';
import {
  MessageUIChange,
  MessageUIPublicationState as State,
  type MessageUI,
  type MessageUIPublication
} from '@chatto/api-types/api/v1/message_ui_pb';
import type { RealtimeEvent } from '@chatto/api-types/realtime/v1/realtime_pb';
import {
  genUISubmitForm,
  validGenUISubmission,
  validateGenUI,
  type GenUIDocument,
  type GenUIAction
} from '../genui.js';
import type { RequestOptions } from './types.js';
import { StaleResponseError } from '../api/connect.js';

export interface MessageUITarget {
  roomId: string;
  /** Original ID. For an echo use echoOfEventId. */
  messageId: string;
}
export interface GenUIView {
  id: string;
  document: GenUIDocument;
}
export interface GenUIInteraction extends MessageUITarget {
  id: string;
  /** Authenticated account that activated this button. */
  actorId: string;
  createdAt: string;
  view: GenUIView;
  action: GenUIAction;
  /** Private user input from an explicit submit button. Never log these values. */
  submission?: { formId: string; values: Record<string, string> };
}
export type MessageUIPublicationStatus =
  | { status: 'available'; revision: string }
  | { status: 'unavailable'; revision?: string }
  | { status: 'unsupported' };
export type MessageUIState =
  | {
      status: 'available';
      /** Stable across updates to the same attachment. An empty ID prevents draft reuse. */
      instanceId: string;
      view: GenUIView;
      /** Live edits for this view. Copy the map to keep a point-in-time snapshot. */
      edits?: ReadonlyMap<string, string>;
      pendingAction?: string;
    }
  | { status: 'unavailable' | 'removed' | 'unsupported' | 'loading' }
  | { status: 'error'; error: unknown };
/** Omit userId for shared. A null document explicitly clears that audience. */
export interface MessageUIViewChange {
  userId?: string;
  document: GenUIDocument | null;
}
export interface MessageUIUpdateOptions extends RequestOptions {
  /** Omit to read the current revision. Null requires an absent snapshot. */
  expectedRevision?: string | null;
}
export interface UIMessageOptions extends RequestOptions {
  ui?: GenUIDocument;
}
export interface CreateMessageResult {
  id: string;
  publication?: MessageUIPublicationStatus;
}
export interface PostMessageResult {
  ids: string[];
  publication?: MessageUIPublicationStatus;
}
export type Messages = Client<typeof MessageService>;

export function encodeDocument(document: GenUIDocument) {
  const result = validateGenUI(document);
  if (!result.ok) throw new TypeError(result.error);
  return { json: JSON.stringify(result.document) };
}

export function publication(p?: MessageUIPublication): MessageUIPublicationStatus {
  if (!p) return { status: 'unsupported' };
  if (p.state === State.MESSAGE_UI_PUBLICATION_STATE_AVAILABLE && p.revision)
    return { status: 'available', revision: p.revision };
  if (p.state === State.MESSAGE_UI_PUBLICATION_STATE_UNAVAILABLE)
    return { status: 'unavailable', revision: p.revision };
  throw new Error('Invalid publication response');
}

export function effectiveView(v?: MessageUI): MessageUIState {
  if (!v) return { status: 'removed' };
  if (!v.view?.id || !v.view.document) return { status: 'unavailable' };
  const decoded = validateGenUI(v.view.document.json);
  if (!decoded.ok)
    return { status: decoded.error === 'unsupported_version' ? 'unsupported' : 'unavailable' };
  return {
    status: 'available',
    instanceId: v.instanceId,
    view: { id: v.view.id, document: decoded.document }
  };
}

export function readFailure(error: unknown): MessageUIState {
  if (error instanceof ConnectError) {
    if (error.code === Code.Unimplemented) return { status: 'unsupported' };
    if (error.code === Code.NotFound || error.code === Code.PermissionDenied)
      return { status: 'removed' };
  }
  return { status: 'error', error };
}

/** Decode the private activation without retaining any protobuf objects. */
export function interactionFromEvent(event: RealtimeEvent): GenUIInteraction | undefined {
  if (event.event.case !== 'messageUiInteractionRequested') return;
  const e = event.event.value;
  const result = validateGenUI(e.view?.document?.json);
  if (
    !result.ok ||
    !event.actorId ||
    !event.createdAt ||
    !e.interactionId ||
    !e.view?.id ||
    !e.roomId ||
    !e.messageEventId ||
    !e.actionId
  )
    throw new Error('Invalid GenUI interaction');
  const action: GenUIAction = { id: e.actionId };
  if (e.dataJson !== undefined) {
    let data: unknown;
    try {
      data = JSON.parse(e.dataJson);
    } catch {
      throw new Error('Invalid GenUI action data');
    }
    if (!data || typeof data !== 'object' || Array.isArray(data))
      throw new Error('Invalid GenUI action data');
    action.data = Object.fromEntries(Object.entries(data));
  }
  const form = genUISubmitForm(result.document, e.actionId);
  let submission: GenUIInteraction['submission'];
  if (form || e.submission) {
    if (!form || e.submission?.formId !== form.id) throw new Error('Invalid GenUI submission');
    const values = Object.fromEntries(e.submission.fields.map(({ name, value }) => [name, value]));
    if (
      Object.keys(values).length !== e.submission.fields.length ||
      !validGenUISubmission(form, values)
    )
      throw new Error('Invalid GenUI submission');
    submission = { formId: form.id, values };
    action.submit = true;
  }
  return {
    ...(submission ? { submission } : {}),
    id: e.interactionId,
    actorId: event.actorId,
    createdAt: event.createdAt.toDate().toISOString(),
    roomId: e.roomId,
    messageId: e.messageEventId,
    view: { id: e.view.id, document: result.document },
    action
  };
}

/** Operations on one original message. Retained handles cannot cross a privacy reset. */
export class MessageUIHandle {
  readonly #target;
  readonly #messages;
  readonly #check;
  readonly #refresh;
  constructor(
    messages: Messages,
    { roomId, messageId }: MessageUITarget,
    generation?: () => number,
    refresh?: () => void
  ) {
    this.#messages = messages;
    this.#target = { roomId, eventId: messageId };
    const scope = generation?.();
    this.#check = (signal?: AbortSignal, mutationSucceeded = false) => {
      signal?.throwIfAborted();
      if (scope !== generation?.()) throw new StaleResponseError(mutationSucceeded);
    };
    this.#refresh = refresh;
  }
  /** Read just the caller's effective view. */
  async get({ signal }: RequestOptions = {}): Promise<MessageUIState> {
    this.#check(signal);
    try {
      const { ui } = await this.#messages.getMessageUI(this.#target, {
        signal,
        timeoutMs: 10000
      });
      this.#check(signal);
      return effectiveView(ui);
    } catch (error) {
      this.#check(signal);
      return readFailure(error);
    }
  }
  /** Author-only metadata. A missing attachment returns undefined. */
  async getPublication({ signal }: RequestOptions = {}): Promise<
    MessageUIPublicationStatus | undefined
  > {
    this.#check(signal);
    try {
      const result = await this.#messages.getMessageUIPublication(this.#target, {
        signal,
        timeoutMs: 10000
      });
      this.#check(signal);
      return publication(result.publication);
    } catch (error) {
      this.#check(signal);
      if (error instanceof ConnectError && error.code === Code.NotFound) return;
      if (error instanceof ConnectError && error.code === Code.Unimplemented)
        return { status: 'unsupported' };
      throw error;
    }
  }
  /** Replace or clear audiences atomically. Never retry a conflict. */
  async update(
    changes: readonly MessageUIViewChange[],
    { expectedRevision, signal }: MessageUIUpdateOptions = {}
  ): Promise<MessageUIPublicationStatus> {
    this.#check(signal);
    const encoded = changes.map((change) => {
      const { userId, document } = change;
      // A missing personal target must never turn a private document into a shared one.
      if ('userId' in change && (typeof userId !== 'string' || !userId.trim()))
        throw new TypeError('Expected a personal GenUI user ID');
      return new MessageUIChange({
        audience:
          userId === undefined ? { case: 'shared', value: {} } : { case: 'userId', value: userId },
        operation:
          document === null
            ? { case: 'clear', value: {} }
            : { case: 'replace', value: encodeDocument(document) }
      });
    });
    if (expectedRevision === undefined) {
      const current = await this.getPublication({ signal });
      if (!current) throw new Error('Attaching UI requires expectedRevision: null');
      if (current.status !== 'available') {
        if (current.status === 'unavailable')
          throw new Error('Recovery requires all views and an explicit expectedRevision');
        return current;
      }
      expectedRevision = current.revision;
    }
    this.#check(signal);
    let result;
    try {
      result = await this.#messages.setMessageUI(
        { ...this.#target, changes: encoded, expectedRevision: expectedRevision ?? undefined },
        { signal, timeoutMs: 10000 }
      );
    } catch (error) {
      if (error instanceof ConnectError && error.code === Code.Unimplemented)
        return { status: 'unsupported' };
      throw error;
    }
    this.#check(undefined, true);
    this.#refresh?.();
    return publication(result.publication);
  }
  /** Replace the shared view or attach it with expectedRevision: null. */
  setShared(document: GenUIDocument, options?: MessageUIUpdateOptions) {
    return this.update([{ document }], options);
  }
  /** Replace the full document for one reader. */
  setPersonal(userId: string, document: GenUIDocument, options?: MessageUIUpdateOptions) {
    return this.update([{ userId, document }], options);
  }
  /** Clear the shared view without detaching the UI. */
  clearShared(options?: MessageUIUpdateOptions) {
    return this.update([{ document: null }], options);
  }
  /** Restore the shared view for this reader. */
  clearPersonal(userId: string, options?: MessageUIUpdateOptions) {
    return this.update([{ userId, document: null }], options);
  }
  /** Detach the current UI, including all personal views. */
  async remove({ signal }: RequestOptions = {}) {
    this.#check(signal);
    await this.#messages.deleteMessageUI(this.#target, { signal, timeoutMs: 10000 });
    this.#check(undefined, true);
    this.#refresh?.();
  }
  /** Submit the exact rendered view. A successful response only confirms publication. */
  async submit(
    view: GenUIView,
    actionId: string,
    {
      signal,
      values,
      idempotencyKey = crypto.randomUUID()
    }: RequestOptions & { idempotencyKey?: string; values?: Record<string, string> } = {}
  ) {
    this.#check(signal);
    try {
      const form = genUISubmitForm(view.document, actionId);
      if (form ? !values || !validGenUISubmission(form, values) : values !== undefined)
        throw new Error('Invalid GenUI submission');
      const submission = values
        ? { fields: Object.entries(values).map(([name, value]) => ({ name, value })) }
        : undefined;
      const { interactionId } = await this.#messages.submitMessageUIAction(
        { ...this.#target, viewId: view.id, actionId, idempotencyKey, submission },
        { signal, timeoutMs: 10000 }
      );
      this.#check(undefined, true);
      if (!interactionId) throw new Error('Missing interaction ID');
      return { interactionId };
    } catch (error) {
      if (
        error instanceof ConnectError &&
        [Code.FailedPrecondition, Code.NotFound, Code.PermissionDenied].includes(error.code)
      )
        this.#refresh?.();
      throw error;
    }
  }
}
