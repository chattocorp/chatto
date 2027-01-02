<!-- @component One reported message with its versions and available actions. -->
<script lang="ts">
  import { onDestroy } from 'svelte';
  import {
    type ReportCaseView,
    createMessageReportAPI,
    allowedReportActions,
    MessageReportAction as Action
  } from '@chatto/client/api/messageReports';
  import { useServerScope } from '$lib/state/servers/scope.svelte';
  import { m } from '$lib/i18n/messages';
  import { ContextMenu, MenuItem, MenuSection, Pill, Panel } from '$lib/ui';
  import { Button } from '$lib/ui/form';
  import { toast } from '$lib/ui/toast';
  import { reportCategories, decisionLabel } from '$lib/components/moderation/reportLabels';
  import { serverIdToSegment } from '$lib/navigation';
  import { resolve } from '$app/paths';

  import UserAvatar from '$lib/components/UserAvatar.svelte';
  import { roomIcon } from '$lib/render/roomIcon';
  import { RoomKind } from '@chatto/client/api/roomDirectory';
  import MessageView from '$lib/components/messages/MessageView.svelte';
  import type { UserAvatarUserView } from '@chatto/client/timeline/users';
  import {
    formatRelativeTime,
    formatDateTime,
    type TimeFormatSettings
  } from '$lib/utils/formatTime';

  let {
    entry,
    now,
    timestampSettings,
    timestampLocale,
    onchoose
  }: {
    entry: ReportCaseView;
    now: Date;
    timestampSettings: TimeFormatSettings;
    timestampLocale: string;
    onchoose: (action: Action, author: string) => void;
  } = $props();
  const categories = $derived(reportCategories());
  const scope = useServerScope();
  const api = scope.connection.getAPI(createMessageReportAPI);
  const controller = new AbortController();
  onDestroy(() => controller.abort());
  let downloading = $state(false);
  let menu = $state<{ id: string; trigger: HTMLElement; anchor: DOMRect } | null>(null);

  function closeMenu() {
    menu?.trigger.focus();
    menu = null;
  }

  function choose(action: Action) {
    closeMenu();
    onchoose(action, displayName(entry.author));
  }
  function displayName(user: UserAvatarUserView) {
    return user.deleted ? m('common.deleted_user') : user.displayName || user.login;
  }

  async function download(
    id: string,
    evidenceId: string,
    index: number,
    file: { size: bigint; name: string }
  ) {
    downloading = true;
    try {
      const blob = await api.attachment(id, evidenceId, index, file.size, controller.signal);
      if (controller.signal.aborted) return;
      const a = document.createElement('a');
      a.href = URL.createObjectURL(blob);
      a.download = file.name;
      a.click();
      URL.revokeObjectURL(a.href);
    } catch {
      if (!controller.signal.aborted) toast.error(m('common.error.generic'));
    } finally {
      downloading = false;
    }
  }
  const title = $derived(
    entry.dm ? m('room.title.direct_message') : entry.room || m('common.group_conversation')
  );
  const icon = $derived(
    roomIcon({
      type: entry.dm ? RoomKind.DM : undefined,
      isConversation: !entry.room
    })
  );
  const available = $derived(allowedReportActions(entry.actions));
  const measures = $derived(
    available.filter((action) => action !== Action.DISMISS && decisionLabel(action))
  );
</script>

{#snippet timestamp(value?: string)}
  {#if value}
    <time
      class="text-xs text-muted"
      datetime={value}
      title={formatDateTime(value, timestampSettings, timestampLocale)}
    >
      {formatRelativeTime(value, timestampSettings, timestampLocale, now)}
    </time>
  {/if}
{/snippet}

<Panel {title}>
  {#snippet titleContent()}
    <span aria-hidden="true" class={['text-muted', icon.className]}>{icon.text}</span>
    <bdi class="wrap-anywhere">{title}</bdi>
  {/snippet}
  {#snippet actions()}
    {#if entry.contextRoomId}
      <a
        class="inline-flex items-center gap-1 text-sm text-muted hover:text-action"
        href={entry.thread
          ? resolve('/chat/[serverId]/[roomId]/[threadId]/m/[messageId]', {
              serverId: serverIdToSegment(scope.serverId),
              roomId: entry.contextRoomId,
              threadId: entry.thread,
              messageId: entry.eventId
            })
          : resolve('/chat/[serverId]/[roomId]/m/[messageId]', {
              serverId: serverIdToSegment(scope.serverId),
              roomId: entry.contextRoomId,
              messageId: entry.eventId
            })}
        >{m('room.sidebar.go_to_message')}<span
          aria-hidden="true"
          class="iconify icon-[uil--arrow-up-right] rtl:-scale-x-100"
        ></span></a
      >
    {/if}
  {/snippet}
  <div class="flex flex-col gap-4 wrap-anywhere">
    {#each entry.evidence as snapshot (snapshot.id)}
      <MessageView
        eventId={entry.eventId}
        actor={entry.author}
        displayName={displayName(entry.author)}
        body={snapshot.unavailable
          ? m('room.moderation.version_unavailable')
          : snapshot.body || (snapshot.files.length ? '' : m('room.genui.no_text'))}
        {timestampSettings}
        {timestampLocale}
        rowClass="hover:bg-transparent desktop-presentation:mx-0 desktop-presentation:pe-2"
      >
        {#snippet headerMeta()}
          {#if snapshot.edited}{m('room.message.meta.edited_short')}
            {@render timestamp(snapshot.edited)}{:else}{@render timestamp(entry.posted)}{/if}
        {/snippet}
        {#snippet afterBody()}
          {#each snapshot.files as file, index (index)}
            <button
              class="text-start link"
              disabled={downloading}
              onclick={() => download(entry.id, snapshot.id, index, file)}
              ><span aria-hidden="true" class="iconify icon-[uil--download-alt]"></span>
              {file.name}</button
            >
            {#if file.description}<p dir="auto">{file.description}</p>{/if}
          {/each}
        {/snippet}
      </MessageView>
      {#each snapshot.reports as report (report.reporter.id)}
        {@const category = categories.find((c) => c.value === String(report.category))}
        <div class="border-t border-border pt-4 text-sm">
          <div class="flex flex-wrap items-center gap-2">
            <Pill tone={category?.tone ?? 'neutral'}>{category?.label ?? m('common.unknown')}</Pill>
            <span class="inline-flex min-w-0 items-center gap-1.5">
              {#if !report.reporter.deleted}<UserAvatar user={report.reporter} size="xs" />{/if}
              <bdi class="font-medium">{displayName(report.reporter)}</bdi>
            </span>
            {@render timestamp(report.time)}
          </div>
          {#if report.note}<p dir="auto" class="mx-2 mt-2 whitespace-pre-wrap">
              {report.note}
            </p>{/if}
        </div>
      {/each}
    {/each}
    <div class="flex flex-wrap justify-end gap-2 border-t border-border pt-3">
      {#if available.includes(Action.DISMISS)}
        <Button size="sm" variant="secondary" onclick={() => choose(Action.DISMISS)}
          >{decisionLabel(Action.DISMISS)}</Button
        >
      {/if}
      {#if measures.length}
        <Button
          size="sm"
          menuExpanded={menu?.id === entry.id}
          onclick={(event) => {
            const trigger = event.currentTarget as HTMLElement;
            menu = { id: entry.id, trigger, anchor: trigger.getBoundingClientRect() };
          }}
        >
          {m('room.moderation.take_action')}
          <span aria-hidden="true" class="iconify icon-[uil--angle-down]"></span>
        </Button>
        {#if menu?.id === entry.id}
          <ContextMenu
            scrollDismissal="all"
            anchor={menu.anchor}
            ariaLabel={m('room.moderation.take_action')}
            onclose={closeMenu}
          >
            <MenuSection>
              {#each measures as action (action)}
                <MenuItem tone="danger" onclick={() => choose(action)}
                  >{decisionLabel(action)}</MenuItem
                >
              {/each}
            </MenuSection>
          </ContextMenu>
        {/if}
      {/if}
    </div>
  </div>
</Panel>
