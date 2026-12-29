import { toastError } from '$lib/utils/errorMessage';
import { SvelteMap } from 'svelte/reactivity';
import type {
  AttachmentUploadUpdate,
  CreateMessageInput,
  CreateMessageResult,
  UpdateMessageInput
} from '@chatto/client/api/messages';
import type { TimelineEventView } from '@chatto/client/timeline/timelineEvents';
import type { MentionRolesStatus } from '@chatto/client/server/mentionRoles';
import { extractMentions, hasRoleOrVirtualMention } from '$lib/mentions';
import { toast } from '$lib/ui/toast';
import { m } from '$lib/i18n/messages';
import {
  MessageSendExpiredError,
  type MessageSendOperation
} from '@chatto/client/messaging/messageSend';
import { StaleResponseError } from '@chatto/client/api/connect';

export type AttachmentSubmissionStatus =
  | { phase: 'preparing' }
  | { phase: 'uploading'; committedBytes: number; totalBytes: number }
  | { phase: 'uploaded' }
  | { phase: 'failed' };

export type PreparedPost = {
  draftKey: string;
  roomId: string;
  bodyToSend: string;
  filesToSend: File[] | null;
  attachmentDescriptions?: Array<{ file: File; description: string }>;
  attachmentAssetIds?: string[];
  threadRootEventId: string | null;
  inReplyTo: string | null;
  linkPreviewToken: string | null;
  alsoSendToChannel: boolean;
  createThread: boolean;
  /** The title of the thread that this post starts. Only with `createThread`. */
  threadTitle?: string;
};

type MessageSubmissionAPI = {
  prepareMessage(input: CreateMessageInput): MessageSendOperation<CreateMessageResult>;
  updateMessage(input: UpdateMessageInput): Promise<unknown>;
};

type ComposerSubmissionDependencies = {
  getAPI: () => MessageSubmissionAPI;
  getMentionRoleStatus: () => MentionRolesStatus;
  loadMentionRoles: () => Promise<boolean>;
  getMentionRoleNames: () => string[];
  onPostSuccess: (post: PreparedPost, event: TimelineEventView | null) => void;
  onPostError?: (error: unknown) => boolean;
};

/**
 * Owns the asynchronous create/edit lifecycle for one mounted composer.
 *
 * Draft and editor cleanup remain callbacks because they belong to the active
 * composer instance and must compare the submitted draft with the currently
 * visible room before clearing anything.
 */
export class ComposerSubmissionState {
  loading = $state(false);
  roleMentionCheckLoading = $state(false);
  roleMentionConfirmationLoading = $state(false);
  pendingRoleMentionConfirmation = $state<PreparedPost | null>(null);
  readonly attachmentStatuses = new SvelteMap<File, AttachmentSubmissionStatus>();

  readonly #dependencies: ComposerSubmissionDependencies;
  // An unchanged failed draft resumes the same client-owned send operation.
  // Success or a terminal retry error releases it. A fresh send needs another click.
  #pendingSend: {
    post: PreparedPost;
    operation: MessageSendOperation<CreateMessageResult>;
  } | null = null;

  constructor(dependencies: ComposerSubmissionDependencies) {
    this.#dependencies = dependencies;
  }

  attachmentStatus(file: File): AttachmentSubmissionStatus | null {
    return this.attachmentStatuses.get(file) ?? null;
  }

  updateAttachmentStatus(update: AttachmentUploadUpdate): void {
    const status: AttachmentSubmissionStatus =
      update.phase === 'uploading'
        ? {
            phase: 'uploading',
            committedBytes: update.committedBytes,
            totalBytes: update.totalBytes
          }
        : { phase: update.phase };
    this.attachmentStatuses.set(update.file, status);
  }

  async requestPost(post: PreparedPost): Promise<void> {
    let rolesAvailable = this.#dependencies.getMentionRoleStatus() === 'ready';
    const roleStatus = this.#dependencies.getMentionRoleStatus();

    if (post.bodyToSend.includes('@') && roleStatus !== 'ready' && roleStatus !== 'failed') {
      this.roleMentionCheckLoading = true;
      try {
        rolesAvailable = await this.#dependencies.loadMentionRoles();
      } finally {
        this.roleMentionCheckLoading = false;
      }
    }

    if (post.bodyToSend && this.#mentionsRoleOrVirtualTarget(post, rolesAvailable)) {
      this.pendingRoleMentionConfirmation = post;
      return;
    }

    await this.#submitPost(post);
  }

  cancelRoleMentionConfirmation(): void {
    this.pendingRoleMentionConfirmation = null;
  }

  async confirmRoleMentionSend(): Promise<void> {
    const pendingPost = this.pendingRoleMentionConfirmation;
    if (!pendingPost || this.roleMentionConfirmationLoading) return;

    this.roleMentionConfirmationLoading = true;
    try {
      await this.#submitPost(pendingPost);
      this.pendingRoleMentionConfirmation = null;
    } finally {
      this.roleMentionConfirmationLoading = false;
    }
  }

  /** Reports whether the edit succeeded after clearing the loading state. */
  async editMessage(input: UpdateMessageInput): Promise<boolean> {
    this.loading = true;
    try {
      await this.#dependencies.getAPI().updateMessage(input);
      return true;
    } catch (error) {
      toastError(error, m('composer.edit_failed'));
      return false;
    } finally {
      this.loading = false;
    }
  }

  #mentionsRoleOrVirtualTarget(post: PreparedPost, rolesAvailable: boolean): boolean {
    const hasKnownRoleOrVirtualMention = hasRoleOrVirtualMention(
      post.bodyToSend,
      this.#dependencies.getMentionRoleNames()
    );
    if (hasKnownRoleOrVirtualMention) return true;
    if (rolesAvailable) return false;

    return extractMentions(post.bodyToSend).length > 0;
  }

  async #submitPost(post: PreparedPost): Promise<void> {
    this.attachmentStatuses.clear();
    for (const file of post.filesToSend ?? []) {
      this.attachmentStatuses.set(file, { phase: 'preparing' });
    }
    this.loading = true;

    try {
      let response: CreateMessageResult;
      let operation: MessageSendOperation<CreateMessageResult> | undefined;
      try {
        if (!this.#pendingSend || !samePreparedPost(this.#pendingSend.post, post)) {
          const operation = this.#dependencies.getAPI().prepareMessage({
            roomId: post.roomId,
            body: post.bodyToSend,
            attachmentAssetIds: post.attachmentAssetIds,
            attachments: post.attachmentAssetIds?.length ? null : post.filesToSend,
            attachmentDescriptions: post.attachmentDescriptions,
            onAttachmentUploadUpdate: (update) => this.updateAttachmentStatus(update),
            threadRootEventId: post.threadRootEventId,
            inReplyTo: post.inReplyTo,
            linkPreviewToken: post.linkPreviewToken,
            alsoSendToChannel: post.alsoSendToChannel,
            createThread: post.createThread,
            threadTitle: post.threadTitle
          });
          this.#pendingSend = {
            post: {
              ...post,
              filesToSend: post.filesToSend?.slice() ?? null,
              attachmentAssetIds: post.attachmentAssetIds?.slice(),
              attachmentDescriptions: post.attachmentDescriptions?.map((entry) => ({ ...entry }))
            },
            operation
          };
        }
        operation = this.#pendingSend.operation;
        response = await operation.send();
      } catch (error) {
        if (![...this.attachmentStatuses.values()].some((status) => status.phase === 'failed')) {
          this.attachmentStatuses.clear();
        }
        if (error instanceof MessageSendExpiredError || error instanceof StaleResponseError) {
          // The old send can have committed. Release it without posting again,
          // and preserve any newer operation while its request is in flight.
          if (this.#pendingSend?.operation === operation) this.#pendingSend = null;
          toast.error(
            error instanceof MessageSendExpiredError
              ? m('composer.send_retry_expired')
              : m('composer.send_retry_reset')
          );
        } else if (!this.#dependencies.onPostError?.(error)) {
          toast.error(m('composer.send_failed'));
          console.error('Error creating message:', error);
        }
        return;
      }

      this.attachmentStatuses.clear();
      this.#pendingSend = null;
      this.#dependencies.onPostSuccess(post, response.event);
    } finally {
      this.loading = false;
    }
  }
}

/** Compare send intent, including File identities, without reading file bytes. */
function samePreparedPost(first: PreparedPost, second: PreparedPost): boolean {
  const firstFiles = first.filesToSend;
  const secondFiles = second.filesToSend;
  const firstDescriptions = first.attachmentDescriptions;
  const secondDescriptions = second.attachmentDescriptions;
  return (
    first.draftKey === second.draftKey &&
    first.roomId === second.roomId &&
    first.bodyToSend === second.bodyToSend &&
    first.threadRootEventId === second.threadRootEventId &&
    first.inReplyTo === second.inReplyTo &&
    // A preview can finish loading after an uncertain send. Keep the original
    // request without that preview. Removing an existing preview is a draft edit.
    (first.linkPreviewToken === null || first.linkPreviewToken === second.linkPreviewToken) &&
    first.alsoSendToChannel === second.alsoSendToChannel &&
    first.createThread === second.createThread &&
    first.threadTitle === second.threadTitle &&
    (first.attachmentAssetIds?.length ?? 0) === (second.attachmentAssetIds?.length ?? 0) &&
    (first.attachmentAssetIds ?? []).every(
      (id, index) => id === second.attachmentAssetIds?.[index]
    ) &&
    (firstFiles?.length ?? 0) === (secondFiles?.length ?? 0) &&
    (firstFiles ?? []).every((file, index) => file === secondFiles?.[index]) &&
    (firstDescriptions?.length ?? 0) === (secondDescriptions?.length ?? 0) &&
    (firstDescriptions ?? []).every((entry, index) => {
      const other = secondDescriptions?.[index];
      return entry.file === other?.file && entry.description === other.description;
    })
  );
}

export function uploadPercentage(status: AttachmentSubmissionStatus): number | null {
  if (status.phase === 'uploaded') return 100;
  if (status.phase !== 'uploading' || status.totalBytes <= 0) return null;
  return Math.min(100, Math.round((status.committedBytes / status.totalBytes) * 100));
}
