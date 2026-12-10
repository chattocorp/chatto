<script module lang="ts">
  export type { MessageComposerApi } from './messageComposerState.svelte';
</script>

<script lang="ts">
  import { page } from '$app/state';
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { prepareFiles } from '$lib/attachments/prepareFiles';
  import { acknowledgeShare, pendingShare } from '$lib/pwa/incomingShare';
  import type { ComposerEditorApi } from './editorTypes';
  import { provideLinkPreview } from '$lib/components/messages/linkPreviewContext';
  import ComposerStatusRow from './ComposerStatusRow.svelte';
  import ComposerShortcutHints from './ComposerShortcutHints.svelte';
  import SlowModeBadge from './SlowModeBadge.svelte';
  import { createMessageAPI } from '@chatto/client/api/messages';
  import { serverUi } from '$lib/state/server/serverUi';
  import { createLinkPreviewAPI } from '@chatto/client/api/linkPreviews';
  import { m } from '$lib/i18n/messages';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { ConfirmDialog, FormDialog, CompactActionButton } from '$lib/ui';
  import { TextArea } from '$lib/ui/form';
  import { toast } from '$lib/ui/toast';
  import { useRoomMembersStore, getComposerContext } from '$lib/state/room';
  import { shouldAutoFocus } from '$lib/utils/shouldAutoFocus';
  import { timeFormatSettingsFor } from '$lib/utils/formatTime';
  import { slowModeRemainingSeconds as remainingSlowModeSeconds } from '$lib/slowMode';
  import { Code, ConnectError } from '@chatto/client/api/connect';
  import { SvelteDate } from 'svelte/reactivity';
  import EmojiAutocomplete from './EmojiAutocomplete.svelte';
  import MentionAutocomplete from './MentionAutocomplete.svelte';
  import RoomAutocomplete from './RoomAutocomplete.svelte';
  import { roomLinkSources } from './roomLinkSources';
  import ComposerLinkPreview from './ComposerLinkPreview.svelte';
  import ComposerAttachmentPreviews from './ComposerAttachmentPreviews.svelte';
  import ComposerFormattingToolbar from './ComposerFormattingToolbar.svelte';
  import ComposerToolbar from './ComposerToolbar.svelte';
  import ComposerModeIndicators from './ComposerModeIndicators.svelte';
  import { MessageComposerState, type MessageComposerProps } from './messageComposerState.svelte';
  import { userPreferences } from '$lib/state/userPreferences.svelte';
  import { loadEditor } from './loadEditor';
  import Deadline from '$lib/lifecycle/Deadline.svelte';
  const serverScope = useServerScope();
  const stores = serverScope.store;
  const serverInfo = stores.serverInfo;
  const roomUnreadStore = serverUi(stores).roomUnread;
  const mentionRolesStore = stores.mentionRoles;

  let {
    roomId,
    inThread,
    placeholder,
    canPost = true,
    canAttach = true,
    slowModeSeconds = 0,
    slowModeNextPostAt = null,
    slowModeBypassed = false,
    autoFocus = true,
    onReady,
    onTyping,
    onMessageSent,
    onThreadMessageSent,
    onEscape,
    showAlsoSendToChannel = false,
    echoToConversation = false,
    showCreateThread = false,
    createThreadRequired = false,
    createThreadDefault = false,
    newTopic,
    variant = 'chat',
    submitLabel,
    onCancel,
    flush = false,
    getLatestThreadRootCandidate = () => null,
    onOpenLatestThread,
    threadsEncouraged = false,
    mentionPriorityUserIds,
    inputStatus
  }: MessageComposerProps = $props();

  const clock = new SvelteDate();
  let optimisticPost = $state<{
    roomId: string;
    threadId: string | undefined;
    createdAt: number;
  } | null>(null);
  const authoritativeNextPostAt = $derived(
    slowModeNextPostAt ? Date.parse(slowModeNextPostAt) : Number.NaN
  );
  const slowModeDeadline = $derived.by<number | null>(() => {
    if (slowModeSeconds <= 0 || slowModeBypassed) return null;
    const optimisticDeadline =
      optimisticPost?.roomId === roomId && optimisticPost.threadId === inThread
        ? optimisticPost.createdAt + slowModeSeconds * 1000
        : Number.NaN;
    const deadlines = [authoritativeNextPostAt, optimisticDeadline].filter(Number.isFinite);
    return deadlines.length > 0 ? Math.max(...deadlines) : null;
  });
  const slowModeRemainingSeconds = $derived(
    Math.min(
      Math.max(0, slowModeSeconds),
      remainingSlowModeSeconds(slowModeDeadline, clock.getTime())
    )
  );
  const slowModeBlocked = $derived(slowModeRemainingSeconds > 0);
  let slowModeBadge: { highlight: () => void } | undefined = $state();
  const editorModule = $derived(loadEditor(userPreferences.composerEditor));
  // A post sends with Cmd/Ctrl+Enter, so Enter can add lines.
  const post = $derived(variant === 'post');
  const sendMode = $derived(post ? 'modifier-enter' : userPreferences.composerSendMode);
  const formattingToolbarVisible = $derived(
    post || userPreferences.composerFormattingToolbarVisible
  );
  const composerId = $props.id();
  const formattingToolbarId = `${composerId}-formatting-toolbar`;
  let descriptionAttachmentIndex = $state<number | null>(null);
  let attachmentDescription = $state('');
  const attachmentDescriptionLength = $derived(Array.from(attachmentDescription.trim()).length);
  const attachmentDescriptionTooLong = $derived(attachmentDescriptionLength > 1000);

  function openAttachmentDescription(index: number) {
    descriptionAttachmentIndex = index;
    attachmentDescription = composer.attachments.filesWithUrls[index]?.description ?? '';
  }

  function closeAttachmentDescription() {
    descriptionAttachmentIndex = null;
    attachmentDescription = '';
  }

  function saveAttachmentDescription() {
    if (descriptionAttachmentIndex === null || attachmentDescriptionTooLong) return;
    composer.attachments.setDescription(descriptionAttachmentIndex, attachmentDescription);
    closeAttachmentDescription();
  }

  $effect(() => {
    const deadline = slowModeDeadline;
    const now = clock.getTime();
    if (deadline === null || deadline <= now) return;
    const remaining = deadline - now;
    const delay = remaining % 1000 || 1000;
    const timeout = window.setTimeout(() => clock.setTime(Date.now()), delay);
    return () => window.clearTimeout(timeout);
  });

  const userSettings = $derived(timeFormatSettingsFor(stores.currentUser.user?.settings));
  const composerContext = getComposerContext();
  const replyState = $derived(composerContext.replyState);
  const membersStore = useRoomMembersStore();
  provideLinkPreview(
    (href) => composer.linkPreviews.previews.get(href),
    (href) => composer.linkPreviews.fetchingURLs.has(href)
  );
  const composer = new MessageComposerState({
    draftReplies: serverUi(stores).draftReplies,
    getRoomId: () => roomId,
    getThreadRootEventId: () => inThread,
    getCanPost: () => canPost,
    getCanAttach: () => canAttach,
    getSlowModeBlocked: () => slowModeBlocked,
    onSlowModeBlocked: () => slowModeBadge?.highlight(),
    getCanCreateThread: () => showCreateThread,
    getCreateThreadRequired: () => createThreadRequired,
    getCreateThreadDefault: () => createThreadDefault,
    getNewTopic: () => newTopic,
    getAutoFocus: () => autoFocus,
    getComposerSendMode: () => sendMode,
    getPlaceholder: () => placeholder,
    getOnReady: () => onReady,
    getCallbacks: () => ({
      onTyping,
      onMessageSent: (event) => {
        clock.setTime(Date.now());
        if (event)
          optimisticPost = { roomId, threadId: inThread, createdAt: Date.parse(event.createdAt) };
        onMessageSent?.(event);
      },
      onThreadMessageSent,
      onEscape
    }),
    onPostError: (error) => {
      if (slowModeSeconds <= 0 || !(error instanceof ConnectError)) return false;
      if (error.code !== Code.ResourceExhausted) return false;
      toast.error(m('composer.slow_mode_rejected'));
      return true;
    },
    context: composerContext,
    getMembers: () => membersStore().members,
    isUserDeactivated: (userId) => stores.projection.users.isDeactivated(userId),
    getMentionPriorityUserIds: () => mentionPriorityUserIds,
    get membersStore() {
      return membersStore();
    },
    mentionRolesStore,
    serverInfo,
    roomUnreadStore,
    getMessageAPI: () => serverScope.connection.getAPI(createMessageAPI),
    getLinkPreviewAPI: () => serverScope.connection.getAPI(createLinkPreviewAPI)
  });
  // The latest room thread, unless the draft already has a destination.
  const latestThread = $derived(
    inThread || composer.isEditing || replyState.messageEventId
      ? null
      : getLatestThreadRootCandidate()
  );
  // Suggest the thread while the user writes a room draft, not on an empty composer.
  const latestThreadSuggestion = $derived(
    latestThread && composer.canSubmit && latestThread.expiresAt > clock.getTime()
      ? latestThread.threadRootEventId
      : null
  );

  async function editorReady(api: ComposerEditorApi) {
    composer.handleEditorReady(api);
    const id = page.state?.incomingShare;
    const delivery = pendingShare(id);
    if (!delivery || inThread || delivery.store !== stores || delivery.roomId !== roomId) return;

    // Preparation may outlive the editor, account, or navigation that started it.
    const current = () =>
      pendingShare(page.state?.incomingShare) === delivery &&
      serverScope.isCurrent() &&
      composer.editorApi === api &&
      roomId === delivery.roomId;
    try {
      const files = await prepareFiles(delivery.share.files);
      if (!current()) return;
      if (composer.acceptShare(delivery.share.text, files)) {
        acknowledgeShare(delivery);
        return;
      }
    } catch {
      if (!current()) return;
      toast.error(m('common.action_unavailable'));
    }
    await goto(resolve('/share'), { replaceState: true, state: { incomingShare: id } });
  }

  let expandedDraftObserved = $state(false);
  // A post always shows the editor above its actions.
  const expandedDraft = $derived(post || expandedDraftObserved);
  const emptyDraft = $derived(composer.message.length === 0);

  /** Keep an expanded draft stable when the extra text width removes a wrap. */
  function observeEditorHeight(node: HTMLDivElement) {
    // Reset when the draft is cleared, its destination changes, or edit mode changes.
    void roomId;
    void inThread;
    void composer.isEditing;
    const empty = emptyDraft;
    expandedDraftObserved = false;
    let frame = 0;
    const observer = new ResizeObserver(() => {
      const editor = node.querySelector<HTMLElement>('[contenteditable]');
      if (empty || !editor) return;
      const style = getComputedStyle(editor);
      const lineHeight = Number.parseFloat(style.lineHeight);
      const padding = Number.parseFloat(style.paddingTop) + Number.parseFloat(style.paddingBottom);
      if (editor.getBoundingClientRect().height > lineHeight * 1.5 + padding) {
        // Change layout outside ResizeObserver delivery to avoid resize loops.
        cancelAnimationFrame(frame);
        frame = requestAnimationFrame(() => {
          observer.disconnect();
          expandedDraftObserved = true;
        });
      }
    });
    observer.observe(node);
    return () => {
      observer.disconnect();
      cancelAnimationFrame(frame);
    };
  }
</script>

<!-- Pointer convenience that focuses the editor from the padding. The editor itself is keyboard-focusable. -->
<!-- svelte-ignore a11y_no_static_element_interactions -->
<div
  data-testid="message-composer"
  class={[
    '@container/composer flex min-w-0 flex-col gap-1',
    flush ? 'py-2' : 'p-2',
    // A post grows with its content. A reply starts five lines high, and the
    // first post of a new topic about eleven.
    post && '[--composer-max-height:none]',
    post &&
      (newTopic
        ? '[--composer-min-height:16rem] [&_.ProseMirror]:min-h-64'
        : '[--composer-min-height:7.5rem] [&_.ProseMirror]:min-h-30')
  ]}
  onpointerdown={(event) => {
    const target = event.target;
    // Keep this on pointerdown: a release-time click after selecting into the
    // padding would refocus the editor and collapse the selection.
    if (
      event.button === 0 &&
      target instanceof Element &&
      !target.closest('button, a, input, label, select, [data-composer-editor]')
    ) {
      // The padding click must not move focus or selection after we restore the caret.
      event.preventDefault();
      composer.editorApi?.focus();
    }
  }}
>
  <ComposerShortcutHints disabled={composer.inputDisabled} {sendMode} />
  <ComposerLinkPreview state={composer.linkPreviews} />
  <ComposerAttachmentPreviews
    attachments={composer.attachments}
    disabled={composer.submission.loading}
    getSubmissionStatus={(file) => composer.submission.attachmentStatus(file)}
    onremove={(index) => composer.attachments.removeFile(index)}
    ondescription={openAttachmentDescription}
  />

  {#if canAttach && !composer.isEditing}
    <input
      bind:this={composer.fileInputElement}
      type="file"
      multiple
      onchange={(event) => composer.handleFileSelect(event)}
      class="hidden"
    />
  {/if}

  {#if formattingToolbarVisible}
    <ComposerFormattingToolbar
      id={formattingToolbarId}
      formattingState={composer.formattingState}
      indentState={composer.indentState}
      editorApi={composer.editorApi}
      inputDisabled={composer.inputDisabled}
    />
  {/if}

  <!-- The shared status row stays outside the dimmed input surface. -->
  <div class="relative min-w-0">
    <ComposerStatusRow>
      {@render inputStatus?.()}
      <SlowModeBadge
        bind:this={slowModeBadge}
        seconds={slowModeSeconds}
        remaining={slowModeRemainingSeconds}
        bypassed={slowModeBypassed}
      />
    </ComposerStatusRow>
    <div
      data-testid="composer-input-surface"
      class="relative chat-input-surface min-w-0 px-2.5 py-1.5"
      class:opacity-50={composer.inputDisabled}
    >
      <ComposerModeIndicators
        {latestThreadSuggestion}
        threadsEncouraged={threadsEncouraged && !inThread}
        onopenlatestthread={(threadRootEventId) => {
          composer.moveDraftToThread(threadRootEventId);
          onOpenLatestThread?.(threadRootEventId);
        }}
        inReplyTo={replyState.messageEventId ?? undefined}
        replyDisplayName={replyState.actorDisplayName || undefined}
        replyIdentity={replyState.actorIdentity}
        replyExcerpt={replyState.excerpt || undefined}
        isEditing={composer.isEditing}
        {expandedDraft}
        oncancelreply={() => replyState.cancelReply()}
        oncanceledit={() => composer.cancelEdit()}
      />
      <div
        class={[
          post
            ? 'flex min-w-0 flex-col gap-1'
            : 'grid min-w-0 grid-cols-[auto_minmax(0,1fr)] items-start gap-1',
          !expandedDraft &&
            '@min-[400px]/composer:flex @min-[400px]/composer:items-end @min-[400px]/composer:comfortable-density:items-center'
        ]}
      >
        {#if composer.autocomplete.emoji}
          <EmojiAutocomplete
            bind:this={composer.autocomplete.emojiRef}
            query={composer.autocomplete.emoji.query}
            results={composer.autocomplete.emoji.results}
            onSelect={(emoji) => composer.autocomplete.selectEmoji(emoji)}
            onClose={() => composer.autocomplete.closeEmoji()}
          />
        {/if}

        {#if composer.autocomplete.mention}
          <MentionAutocomplete
            bind:this={composer.autocomplete.mentionRef}
            query={composer.autocomplete.mention.query}
            members={composer.mentionCandidates}
            roles={composer.mentionRoles}
            prioritizedUserIds={composer.mentionPriorityUserIds}
            onSelect={(login) => composer.autocomplete.selectMention(login)}
            onClose={() => composer.autocomplete.closeMention()}
          />
        {/if}

        {#if composer.autocomplete.room}
          <RoomAutocomplete
            bind:this={composer.autocomplete.roomRef}
            query={composer.autocomplete.room.query}
            sources={roomLinkSources(serverScope.serverId)}
            onSelect={(url) => composer.autocomplete.selectRoom(url)}
            onClose={() => composer.autocomplete.closeRoom()}
          />
        {/if}

        {#if !post}
          <CompactActionButton
            touchFriendly
            wrapperClass={expandedDraft ? undefined : '@min-[400px]/composer:compact-density:mb-1'}
            label={m('composer.formatting_options')}
            type="button"
            onpointerdown={(event) => event.preventDefault()}
            onclick={() =>
              (userPreferences.composerFormattingToolbarVisible =
                !userPreferences.composerFormattingToolbarVisible)}
            aria-controls={formattingToolbarId}
            aria-expanded={userPreferences.composerFormattingToolbarVisible}
            aria-pressed={userPreferences.composerFormattingToolbarVisible}
            title={m('composer.formatting_options')}
            class={[
              'text-sm font-semibold',
              userPreferences.composerFormattingToolbarVisible
                ? 'bg-surface-emphasized text-text'
                : 'text-muted hover:bg-surface-emphasized hover:text-text'
            ]}
          >
            <span aria-hidden="true">Aa</span>
          </CompactActionButton>
        {/if}

        <div
          {@attach observeEditorHeight}
          class={[
            '-order-1 col-span-2 min-h-9 min-w-0 flex-1 px-0.5 py-0.5',
            !expandedDraft && '@min-[400px]/composer:order-none'
          ]}
          data-testid="composer-editor-row"
        >
          {#await editorModule}
            <div class="min-h-8 min-w-0" aria-hidden="true"></div>
          {:then { default: Editor }}
            <Editor
              placeholder={composer.currentPlaceholder}
              editable={composer.editorEditable}
              readOnly={composer.submission.loading}
              autofocus={autoFocus && shouldAutoFocus()}
              testid={composer.testid}
              onUpdate={(text) => composer.handleEditorUpdate(text)}
              onKeyDown={(event) => composer.handleEditorKeyDown(event)}
              onPaste={(event) => composer.handlePaste(event)}
              onFormattingStateChange={(formatting) =>
                (composer.formattingState = { ...formatting })}
              onIndentStateChange={(state) => (composer.indentState = { ...state })}
              onReady={editorReady}
              onDestroy={(api) => composer.handleEditorDestroyed(api)}
            />
          {/await}
        </div>

        <ComposerToolbar
          serverId={serverScope.serverId}
          editorApi={composer.editorApi}
          inputDisabled={composer.inputDisabled}
          {canAttach}
          isEditing={composer.isEditing}
          canSubmit={composer.canSubmit}
          fileInputElement={composer.fileInputElement}
          timeSettings={userSettings}
          showCreateThread={showCreateThread && !composer.isEditing && !inThread}
          createThread={createThreadRequired || composer.createThread}
          {createThreadRequired}
          onToggleCreateThread={() => (composer.createThread = !composer.createThread)}
          showAlsoSendToChannel={(showAlsoSendToChannel && !composer.isEditing) ||
            composer.showEditEchoToggle}
          {echoToConversation}
          alsoSendToChannel={composer.alsoSendToChannel}
          onToggleAlsoSendToChannel={() =>
            (composer.alsoSendToChannel = !composer.alsoSendToChannel)}
          submitLabel={post ? submitLabel : undefined}
          onCancel={post ? onCancel : undefined}
          onsubmit={() => composer.submit()}
        />
      </div>
    </div>
  </div>
</div>

{#if composer.submission.pendingRoleMentionConfirmation}
  <ConfirmDialog
    title={m('composer.role_mention_confirm_title')}
    tone="warning"
    actionLabel={m('composer.send_anyway')}
    actionIcon="iconify icon-[uil--telegram-alt]"
    loading={composer.submission.roleMentionConfirmationLoading}
    onconfirm={() => composer.submission.confirmRoleMentionSend()}
    onclose={() => composer.submission.cancelRoleMentionConfirmation()}
  >
    {m('composer.role_mention_confirm_body')}
  </ConfirmDialog>
{/if}

{#if descriptionAttachmentIndex !== null}
  <FormDialog
    visible
    title={m('room.attachment.description_title')}
    disabled={attachmentDescriptionTooLong}
    onsubmit={saveAttachmentDescription}
    onclose={closeAttachmentDescription}
  >
    <TextArea
      id={`${composerId}-attachment-description`}
      label={m('room.attachment.description_label')}
      description={m('room.attachment.description_help')}
      rows={5}
      bind:value={attachmentDescription}
      error={attachmentDescriptionTooLong
        ? m('room.attachment.description_too_long', { max: 1000 })
        : undefined}
    />
  </FormDialog>
{/if}

{#if latestThread}
  <!-- Refresh the clock when the suggestion expires, so the hint disappears. -->
  <Deadline at={latestThread.expiresAt} onreached={() => clock.setTime(Date.now())} />
{/if}
